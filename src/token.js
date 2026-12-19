'use strict';

/** Bot Token 格式校验、脱敏与 Telegram getMe 验证。Token 绝不写日志。 */

// BotFather Token 形如 123456789:AAE...（数字 bot id + 冒号 + 35 位左右字符）
const TOKEN_RE = /\b(\d{5,}:[A-Za-z0-9_-]{30,})\b/;
const TOKEN_GLOBAL_RE = /\b\d{5,}:[A-Za-z0-9_-]{30,}\b/g;
const BOT_URL_TOKEN_RE = /bot\d+:[A-Za-z0-9_-]+/g;

function extractToken(text) {
  const m = String(text || '').match(TOKEN_RE);
  return m ? m[1] : null;
}

function isValidTokenFormat(token) {
  return typeof token === 'string' && new RegExp(`^${TOKEN_RE.source.slice(2, -2)}$`).test(token.trim());
}

/** 抹除任意日志/错误文案中的明文 Bot Token（含 API URL 中的 bot<token>） */
function redactToken(text, extraToken = '') {
  let out = String(text ?? '')
    .replace(BOT_URL_TOKEN_RE, 'bot<token>')
    .replace(TOKEN_GLOBAL_RE, '<token>');
  if (extraToken) out = out.split(extraToken).join('<token>');
  return out;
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
    return { ok: false, reason: 'network', message: redactToken(e.message || '网络异常', token) };
  }
  let body = null;
  try { body = await res.json(); } catch { /* 非 JSON 响应按 api 错误处理 */ }
  if (res.status === 401 || body?.error_code === 401) {
    return { ok: false, reason: 'unauthorized', message: 'Token 无效或已被吊销' };
  }
  if (!res.ok || !body?.ok || !body.result?.id) {
    return { ok: false, reason: 'api', message: redactToken(body?.description || `HTTP ${res.status}`, token) };
  }
  const r = body.result;
  if (!r.is_bot) return { ok: false, reason: 'api', message: '这不是一个机器人账号的 Token' };
  return { ok: true, bot: { id: r.id, username: r.username || '', firstName: r.first_name || '' } };
}

module.exports = { extractToken, isValidTokenFormat, redactToken, getMe, TOKEN_RE };
