'use strict';

/**
 * porchlight-platform 入口：平台主机器人（长轮询）+ 租户监督进程。
 * 配置不全时干净退出并说明缺什么，不抛堆栈。
 */

const path = require('node:path');
const { loadConfig, configProblems } = require('./config');
const { createCipher } = require('./crypto');
const { PlatformDB } = require('./db');
const { Supervisor } = require('./supervisor');
const { createHostBot, setupCommandMenus } = require('./host');
const { redactToken } = require('./token');

async function main() {
  const config = loadConfig();
  const problems = configProblems(config);
  if (problems.length) {
    console.error('[启动失败] 配置不完整：');
    for (const p of problems) console.error('  - ' + p);
    console.error('请编辑项目根目录 .env 后重试（参考 .env.example）。');
    process.exit(2);
  }

  const cipher = createCipher(config.platformSecret);
  const db = new PlatformDB(path.join(config.dataDir, 'platform.db'));

  let hostBot = null;
  const supervisor = new Supervisor({
    runtimeEntry: config.runtimeEntry,
    dataDir: config.dataDir,
    extraEnv: {
      MESSAGE_LOG: config.tenantMessageLog ? 'true' : 'false',
      DISABLE_BROADCAST: config.tenantDisableBroadcast ? 'true' : 'false',
    },
    onTenantError: (ownerId, kind, message) => {
      db.setTenantStatus(ownerId, 'error');
      console.error(`[supervisor] 租户 ${ownerId} 出错(${kind})，已停下并通知主人`);
      hostBot?.api.sendMessage(ownerId, `⚠️ ${message}`).catch(() => {});
    },
  });

  hostBot = createHostBot({ config, db, cipher, supervisor });

  let me;
  try {
    me = await hostBot.api.getMe();
  } catch (e) {
    console.error(`[启动失败] 平台机器人 Token 无效或无法连接 Telegram：${redactToken(e.description || e.message, config.hostBotToken)}`);
    process.exit(1);
  }

  let recovered = 0;
  for (const tenant of db.listTenants()) {
    if (tenant.status !== 'running') continue;
    try {
      supervisor.start(tenant.owner_id, cipher.decrypt(tenant.token_enc));
      recovered += 1;
    } catch (e) {
      console.error(`[supervisor] 租户 ${tenant.owner_id} Token 解密失败，已标记 error：${e.message}`);
      db.setTenantStatus(tenant.owner_id, 'error');
    }
  }

  let stopping = false;
  async function shutdown(signal) {
    if (stopping) return;
    stopping = true;
    console.log(`\n收到 ${signal}，正在停止平台与全部租户……`);
    try { await hostBot.stop(); } catch { /* 忽略 */ }
    await supervisor.stopAll();
    try { db.close(); } catch { /* 忽略 */ }
    process.exit(0);
  }
  process.once('SIGINT', () => shutdown('SIGINT'));
  process.once('SIGTERM', () => shutdown('SIGTERM'));

  await setupCommandMenus(hostBot, config.adminId);

  await hostBot.start({
    onStart: () => {
      console.log(`✅ 狂三本体已苏醒：@${me.username}（站长 ADMIN_ID=${config.adminId}，分身上限 ${config.maxTenants}，已唤醒 ${recovered} 个分身）`);
    },
  });
}

main().catch((e) => {
  console.error('[启动失败]', redactToken(e.message));
  process.exit(1);
});
