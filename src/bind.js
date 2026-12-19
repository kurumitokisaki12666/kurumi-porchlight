'use strict';

/**
 * 绑定逻辑（与 Telegram 收发解耦，getMe 可注入 mock）。
 * 返回 { ok:true, tenant, replaced } 或 { ok:false, code, message }。
 * code: banned | not_verified | bad_format | invalid_token | already_has |
 *       bot_taken | full | getme_failed
 */

const { isValidTokenFormat } = require('./token');

async function attemptBind({ db, cipher, ownerId, token, getMe, maxTenants, replace = false }) {
  const user = db.getUser(ownerId);
  if (user?.banned) return { ok: false, code: 'banned', message: '你的账号已被本体封禁，不能召唤分身。' };
  if (!db.isVerified(ownerId)) return { ok: false, code: 'not_verified', message: '请先完成人机验证，再来召唤分身。' };
  if (!isValidTokenFormat(token)) {
    return { ok: false, code: 'bad_format', message: '这看起来不像 BotFather 的 Token，格式应为「数字:一串字符」。请检查后重新发送。' };
  }

  // 快速前置检查（避免无效请求打 Telegram API）
  const existing = db.getTenantByOwner(ownerId);
  if (existing && !replace) {
    return { ok: false, code: 'already_has', message: `你已经有分身 No.${existing.clone_no}（@${existing.bot_username}）了，每人限召唤 1 个。如需更换，请用菜单里的「更换 Token」。` };
  }
  if (!existing && db.countTenants() >= maxTenants) {
    return { ok: false, code: 'full', message: `影子里的位置已满（上限 ${maxTenants} 个分身），暂时不能召唤新的，请稍后再来或联系站长。` };
  }

  const me = await getMe(token);
  if (!me.ok) {
    if (me.reason === 'unauthorized') {
      return { ok: false, code: 'invalid_token', message: '这个 Token 无效或已被吊销，请在 @BotFather 确认后重新发送。' };
    }
    return { ok: false, code: 'getme_failed', message: `暂时无法验证这个 Token（${me.message}），请稍后再试。` };
  }

  // 事务内原子复核配额、去重与写入，消除并发 TOCTOU 竞态
  const tokenEnc = cipher.encrypt(token);
  const res = db.bindTenantAtomic({
    ownerId,
    botId: me.bot.id,
    botUsername: me.bot.username,
    tokenEnc,
    maxTenants,
    replace,
  });

  if (!res.ok) {
    if (res.code === 'banned') return { ok: false, code: 'banned', message: '你的账号已被本体封禁，不能召唤分身。' };
    if (res.code === 'already_has') {
      return { ok: false, code: 'already_has', message: `你已经有分身 No.${res.existing.clone_no}（@${res.existing.bot_username}）了，每人限召唤 1 个。如需更换，请用菜单里的「更换 Token」。` };
    }
    if (res.code === 'full') {
      return { ok: false, code: 'full', message: `影子里的位置已满（上限 ${maxTenants} 个分身），暂时不能召唤新的，请稍后再来或联系站长。` };
    }
    if (res.code === 'bot_taken') {
      return { ok: false, code: 'bot_taken', message: `@${me.bot.username} 已经是别人的分身了，不能重复召唤。` };
    }
  }
  return { ok: true, tenant: res.tenant, replaced: res.replaced };
}

module.exports = { attemptBind };
