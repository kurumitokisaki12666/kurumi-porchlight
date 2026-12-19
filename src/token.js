'use strict';

/** Bot Token 格式校验与 Telegram getMe 验证。Token 绝不写日志。 */

// BotFather Token 形如 123456789:AAE...（数字 bot id + 冒号 + 35 位左右字符）
const TOKEN_RE = /\b(\d{5,}:[A-Za-z0-9_-]{30,})\b/;

function extractToken(text) {
  const m = String(text || '').match(TOKEN_RE);
  return m ? m[1] : null;
}

function isValidTokenFormat(token) {
  return typeof token === 'string' && new RegExp(`^${TOKEN_RE.source.slice(2, -2)}$`).test(token.trim());
}

/**
 * 调 Telegram getMe 验证 Token。
 * 返回 { ok:true, bot:{id, username, firstName} } 或 { ok:false, reason:'unauthorized'|'network'|'api', message }
 * fetchImpl 可注入以便测试 mock。
 */
async function getMe(token, fetchImpl = fetch) {
  let res;
  try {
    res = await fetchImpl(`https://api.telegram.org/bot${token}/getMe`, {
      signal: AbortSignal.timeout(10000),
    });
  } catch (e) {
    return { ok: false, reason: 'network', message: e.message };
  }
  let body = null;
  try { body = await res.json(); } catch { /* 非 JSON 响应按 api 错误处理 */ }
  if (res.status === 401 || body?.error_code === 401) {
    return { ok: false, reason: 'unauthorized', message: 'Token 无效或已被吊销' };
  }
  if (!res.ok || !body?.ok || !body.result?.id) {
    return { ok: false, reason: 'api', message: body?.description || `HTTP ${res.status}` };
  }
  const r = body.result;
  if (!r.is_bot) return { ok: false, reason: 'api', message: '这不是一个机器人账号的 Token' };
  return { ok: true, bot: { id: r.id, username: r.username || '', firstName: r.first_name || '' } };
}

module.exports = { extractToken, isValidTokenFormat, getMe, TOKEN_RE };
