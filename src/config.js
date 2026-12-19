'use strict';

const path = require('node:path');
require('dotenv').config({ path: path.join(__dirname, '..', '.env') });

const rootDir = path.join(__dirname, '..');

function bool(v, def) {
  if (v == null || v === '') return def;
  return ['1', 'true', 'yes', 'on'].includes(String(v).toLowerCase());
}

function loadConfig(env = process.env) {
  const dataDirRaw = env.DATA_DIR || 'data';
  return {
    hostBotToken: (env.HOST_BOT_TOKEN || '').trim(),
    adminId: Number(env.ADMIN_ID || 0),
    platformSecret: env.PLATFORM_SECRET || '',
    maxTenants: Math.max(1, Number(env.MAX_TENANTS || 25) || 25),
    dataDir: path.isAbsolute(dataDirRaw) ? dataDirRaw : path.join(rootDir, dataDirRaw),
    runtimeEntry: path.join(rootDir, 'tenant-runtime', 'src', 'index.js'),
    // 分身运行时可选开关（默认宽松方便使用，站长可按需在 .env 收紧）
    tenantMessageLog: bool(env.TENANT_MESSAGE_LOG, true),
    tenantDisableBroadcast: bool(env.TENANT_DISABLE_BROADCAST, false),
  };
}

/** 返回缺失/不合法的配置项列表，空数组表示可启动。 */
function configProblems(config) {
  const problems = [];
  if (!config.hostBotToken) problems.push('HOST_BOT_TOKEN 未填写（在 @BotFather 新建平台机器人后填入 .env）');
  if (!config.adminId) problems.push('ADMIN_ID 未填写（平台站长的 Telegram 数字 ID）');
  if (!config.platformSecret || config.platformSecret.length < 16) {
    problems.push('PLATFORM_SECRET 未设置或太短（至少 16 字符，用于加密租户 Token）');
  }
  return problems;
}

module.exports = { loadConfig, configProblems, rootDir };
