'use strict';

/**
 * 平台本体机器人「狂三的刻刻帝 · 分身托管」：
 * /start → 人机验证（算术/表情找图两题型 mix）→ 绑定自己的
 * BotFather Token → 平台拉起专属私聊分身。
 *
 * 界面为单消息面板：欢迎卡/菜单/绑定引导/分身详情/删除确认都在
 * 同一条消息上原地编辑切换，不刷屏。站长 /admin 管理平台，
 * /ban、/unban、/deltenant、/reverify 均限私聊可用。
 */

const fs = require('node:fs');
const { Bot, InlineKeyboard } = require('grammy');
const { buildChallenge, judgeChallenge } = require('./captcha');
const { extractToken, redactToken, getMe: defaultGetMe } = require('./token');
const { attemptBind } = require('./bind');
const { MAX_VERIFY_FAILS } = require('./db');

const AWAITING_TTL_MS = 10 * 60_000;
const BIND_RATE_MAX = 10; // 宽松限流：10 分钟内最多 10 次绑定尝试
const BIND_RATE_WINDOW_MS = 10 * 60_000;
const SKIP_RATE_MAX = 15; // 宽松限流：60 秒内最多换题 15 次（真人无感，防脚本刷 429）
const SKIP_RATE_WINDOW_MS = 60_000;
const MAP_SWEEP_MS = 15 * 60_000;
const NO_PREVIEW = { link_preview_options: { is_disabled: true } };
const SEP = '━━━━━━━━━━━━━━';

const TRUST_NOTICE = [
  '⚠️ <b>在把分身交给我之前，请先看清</b>',
  '你的机器人 Token 会以 AES-256-GCM 加密保存在站长服务器上，由服务器代为运行；访客聊天记录默认按分身设置留存 90 天（可随时「消散分身」清除分身目录与数据库）。',
  '这意味着站长在技术上可以控制这个分身（发消息、看访客记录）。',
  '不同意就不要绑定；绑定后随时可在 @BotFather 吊销 Token，吊销后托管立即失效，分身便会消散。',
].join('\n');

const escapeHtml = (s) => String(s ?? '')
  .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');

const fmtTime = (ts) => new Date(ts).toLocaleString('zh-CN', {
  timeZone: 'Asia/Shanghai', hour12: false,
});

function tenantStatusLabel(tenant, running) {
  if (!tenant) return '尚未召唤 🌑';
  if (tenant.status === 'running') return running ? '苏醒中，正在替你守门 ✅' : '正在苏醒/重启中… 🕰';
  if (tenant.status === 'error') return '已消散待修复 ⚠️';
  return '休息中 ⏸';
}

/* ---------------- 面板视图（纯函数，可测） ---------------- */

function homeView({ db, supervisor, config, userId, banner }) {
  const tenant = db.getTenantByOwner(userId);
  const running = tenant ? supervisor.isRunning(userId) : false;
  const lines = [
    '🕰 <b>狂三的刻刻帝 · 分身托管</b>',
    SEP,
  ];
  if (banner) lines.push(banner, '');
  lines.push(
    '啊啦，欢迎来到刻刻帝的影子之中。',
    '我是时崎狂三的<b>本体</b>——把你自己在 @BotFather 建的机器人交给我，它便会成为我的<b>分身</b>，在这台服务器上替你守着私聊的门。',
    '',
    `👤 你的状态：${db.isVerified(userId) ? '已通过验证 ✅' : '未验证'}`,
    tenant
      ? `🌑 你的分身：<b>No.${tenant.clone_no}</b> @${escapeHtml(tenant.bot_username)} · ${tenantStatusLabel(tenant, running)}`
      : '🌑 你的分身：尚未召唤',
    `👥 影子之中：已有 ${db.countTenants()}/${config.maxTenants} 个分身`,
    SEP,
    '请选择吧——',
  );
  const kb = new InlineKeyboard();
  if (!tenant) {
    kb.text('🕰 召唤我的分身（绑定机器人）', 'menu:bind').row();
  } else {
    kb.text('📋 我的分身', 'menu:my')
      .url('🔗 打开分身', `https://t.me/${tenant.bot_username}`).row();
    if (tenant.status === 'running') kb.text('⏸ 让分身休息（停用）', 'menu:stop');
    else kb.text('▶️ 唤醒分身（启用）', 'menu:start');
    kb.text('🔑 更换 Token', 'menu:replace').row();
    kb.text('🗑 消散分身（删除）', 'menu:delete').row();
  }
  kb.text('❓ 使用说明', 'menu:help');
  return { text: lines.join('\n'), kb };
}

function myView({ db, supervisor, userId, banner }) {
  const tenant = db.getTenantByOwner(userId);
  if (!tenant) return null;
  const running = supervisor.isRunning(userId);
  const lines = [
    `🌑 <b>我的分身 · No.${tenant.clone_no}</b>`,
    SEP,
  ];
  if (banner) lines.push(banner, '');
  lines.push(
    `🤖 机器人：@${escapeHtml(tenant.bot_username)}`,
    `📍 状态：${tenantStatusLabel(tenant, running)}`,
    `🕰 召唤时间：${fmtTime(tenant.created_at)}`,
    '',
    '访客私聊这个分身、过验证后，消息会转发给你；',
    '在分身里回复即可回信，面板/封禁/屏蔽词也在那边管理。',
    SEP,
  );
  const kb = new InlineKeyboard()
    .url('🔗 打开分身（访客入口）', `https://t.me/${tenant.bot_username}`).row();
  if (tenant.status === 'running') kb.text('⏸ 让分身休息（停用）', 'menu:stop');
  else kb.text('▶️ 唤醒分身（启用）', 'menu:start');
  kb.text('🔑 更换 Token', 'menu:replace').row();
  kb.text('🗑 消散分身（删除）', 'menu:delete')
    .text('🏠 返回本体', 'menu:home');
  return { text: lines.join('\n'), kb };
}

function bindView({ mode, tenant }) {
  const replace = mode === 'replace';
  const lines = [
    replace ? '🔑 <b>更换分身的 Token</b>' : '🕰 <b>召唤你的分身</b>',
    SEP,
    '',
    replace
      ? `为分身 No.${tenant.clone_no}（@${escapeHtml(tenant.bot_username)}）换一副新的躯壳，编号与数据保留。`
      : '把你自己的机器人交给我，它便会成为我的分身。',
    '',
    '<b>召唤步骤</b>',
    '1️⃣ 打开 @BotFather，发送 <code>/newbot</code>，按提示给分身起名、设用户名',
    '2️⃣ 把 BotFather 给你的 Token（形如 <code>123456789:AAE…</code>）发到这里',
    '3️⃣ 验证通过后分身立刻苏醒，访客私聊它、消息转发给你',
    '',
    TRUST_NOTICE,
    '',
    '⏳ 请在 <b>10 分钟</b>内把 Token 发给我。',
    '<i>发来后我会立刻删除那条消息，不留痕迹。</i>',
  ];
  const kb = new InlineKeyboard()
    .url('🤖 打开 @BotFather', 'https://t.me/BotFather').row()
    .text('↩️ 取消，返回本体', 'menu:home');
  return { text: lines.join('\n'), kb };
}

function helpView() {
  const lines = [
    '❓ <b>使用说明</b>',
    SEP,
    '',
    '🌑 <b>分身是什么</b>',
    '你绑定自己的机器人 Token 后，本体会在服务器上为你运行一个专属私聊机器人——访客私聊它，消息转发给你，你回复即可回信。',
    '',
    '🕰 <b>规则</b>',
    '· 每人限召唤 1 个分身',
    '· 访客要先过分身里的人机验证（按钮/算术/表情三题型）',
    '· 封禁、屏蔽词、管理面板都在你的分身里操作',
    '· 让分身休息（停用）后它下线但数据保留；消散（删除）清掉分身目录与数据库，不可恢复',
    '· Token 被吊销后分身会消散待修复，用「更换 Token」重新召唤',
    '',
    TRUST_NOTICE,
    SEP,
  ];
  const kb = new InlineKeyboard()
    .text('🕰 召唤我的分身', 'menu:bind')
    .text('🏠 返回本体', 'menu:home');
  return { text: lines.join('\n'), kb };
}

function deleteConfirmView(tenant) {
  const lines = [
    '🗑 <b>消散分身？</b>',
    SEP,
    '',
    `真的要让分身 <b>No.${tenant.clone_no}</b>（@${escapeHtml(tenant.bot_username)}）消散吗？`,
    '',
    '它的访客记录与设置将全部清除，如同从未存在过，<b>不可恢复</b>哦。',
  ];
  const kb = new InlineKeyboard()
    .text('🗑 确认消散（清数据）', 'del:yes')
    .text('↩️ 取消', 'del:no');
  return { text: lines.join('\n'), kb };
}

function noticeView(title, body, kb) {
  return {
    text: [`${title}`, SEP, '', body].join('\n'),
    kb: kb || new InlineKeyboard().text('🏠 返回本体', 'menu:home'),
  };
}

/* ---------------- 本体机器人 ---------------- */

function createHostBot({ config, db, cipher, supervisor, getMe = defaultGetMe }) {
  const bot = new Bot(config.hostBotToken);
  const awaiting = new Map(); // userId -> { mode: 'bind'|'replace', until }
  const bindAttempts = new Map(); // userId -> number[] timestamps
  const skipBuckets = new Map(); // userId -> number[] timestamps
  const panelMsgIds = new Map(); // userId -> { mid, ts }

  // 定期清理过期内存态，防止长时间运行缓增
  const sweepTimer = setInterval(() => {
    const now = Date.now();
    for (const [uid, w] of awaiting.entries()) {
      if (w.until <= now) awaiting.delete(uid);
    }
    for (const [uid, arr] of bindAttempts.entries()) {
      const fresh = arr.filter((t) => now - t < BIND_RATE_WINDOW_MS);
      if (fresh.length) bindAttempts.set(uid, fresh); else bindAttempts.delete(uid);
    }
    for (const [uid, arr] of skipBuckets.entries()) {
      const fresh = arr.filter((t) => now - t < SKIP_RATE_WINDOW_MS);
      if (fresh.length) skipBuckets.set(uid, fresh); else skipBuckets.delete(uid);
    }
    for (const [uid, p] of panelMsgIds.entries()) {
      if (now - p.ts > 48 * 3600_000) panelMsgIds.delete(uid);
    }
  }, MAP_SWEEP_MS);
  sweepTimer.unref?.();

  // 站长命令仅限私聊，防止误拉进群时泄露租户列表
  const isPlatformAdmin = (ctx) => ctx.chat?.type === 'private' && ctx.from?.id === config.adminId;
  const views = { db, supervisor, config };

  /** 面板呈现：回调时原地编辑；命令/文本时删旧面板、在底部发新面板 */
  async function showPanel(ctx, view) {
    const opts = { parse_mode: 'HTML', reply_markup: view.kb, ...NO_PREVIEW };
    if (ctx.callbackQuery) {
      try {
        await ctx.editMessageText(view.text, opts);
        const mid = ctx.callbackQuery.message?.message_id;
        if (mid) panelMsgIds.set(ctx.from.id, { mid, ts: Date.now() });
        return;
      } catch (e) {
        if (String(e.message).includes('message is not modified')) return;
      }
    }
    const old = panelMsgIds.get(ctx.from.id);
    if (old) {
      panelMsgIds.delete(ctx.from.id);
      await ctx.api.deleteMessage(ctx.chat.id, old.mid).catch(() => {});
    }
    const sent = await ctx.reply(view.text, opts);
    panelMsgIds.set(ctx.from.id, { mid: sent.message_id, ts: Date.now() });
  }

  const showHome = (ctx, banner) => showPanel(ctx, homeView({ ...views, userId: ctx.from.id, banner }));

  function isSkipRateLimited(userId) {
    const now = Date.now();
    const arr = (skipBuckets.get(userId) || []).filter((t) => now - t < SKIP_RATE_WINDOW_MS);
    arr.push(now);
    skipBuckets.set(userId, arr);
    return arr.length > SKIP_RATE_MAX;
  }

  /* ---- 验证 ---- */

  async function sendChallenge(ctx) {
    const userId = ctx.from.id;
    const user = db.getUser(userId);
    if (user && user.verify_locked_until > Date.now()) {
      const mins = Math.ceil((user.verify_locked_until - Date.now()) / 60_000);
      await showPanel(ctx, noticeView(
        '🕰 <b>影子暂时关上了</b>',
        `呵呵，答错太多次了呢。\n请 <b>${mins} 分钟</b>后再来，本体会重新出题。`,
        new InlineKeyboard().text('🔄 我已冷静，再试一次', 'vf:retry'),
      ));
      return;
    }
    const c = buildChallenge();
    db.setChallengeKind(userId, c.kind, c.answer);
    await showPanel(ctx, { text: c.text, kb: { inline_keyboard: c.keyboard } });
  }

  async function ensureVerified(ctx) {
    const userId = ctx.from.id;
    db.upsertUser(userId, ctx.from.username || '');
    const user = db.getUser(userId);
    if (user.banned) {
      await showPanel(ctx, noticeView(
        '⛔ <b>已被本体封禁</b>',
        '你的账号已被平台封禁，影子不会再回应你。\n如认为是误封，请联系站长。',
        new InlineKeyboard(),
      ));
      return false;
    }
    if (!db.isVerified(userId)) { await sendChallenge(ctx); return false; }
    return true;
  }

  bot.callbackQuery(/^vf:(.+)$/, async (ctx) => {
    const userId = ctx.from.id;
    const data = ctx.callbackQuery.data;
    const answer = (t) => ctx.answerCallbackQuery(t ? { text: t } : undefined).catch(() => {});
    db.upsertUser(userId, ctx.from.username || '');
    const user = db.getUser(userId);

    if (user.banned) { await answer('你已被平台封禁'); return; }
    if (db.isVerified(userId)) {
      await answer('你已通过验证 ✅');
      await showHome(ctx);
      return;
    }
    if (data === 'vf:retry') {
      await answer();
      await sendChallenge(ctx);
      return;
    }
    if (user.verify_locked_until > Date.now()) {
      await answer('验证已暂时锁定');
      await sendChallenge(ctx);
      return;
    }

    const challenge = db.getChallenge(userId);
    const verdict = judgeChallenge(challenge, data);

    if (verdict === 'skip') {
      if (isSkipRateLimited(userId)) {
        await answer('换题太快啦，请稍等几秒再试');
        return;
      }
      await answer('已换一题 🔄');
      await sendChallenge(ctx);
      return;
    }

    if (!challenge) {
      await answer('题目已过期，已换新题');
      await sendChallenge(ctx);
      return;
    }

    if (verdict === 'ok') {
      db.markVerified(userId);
      await answer('验证通过 ✅');
      await showHome(ctx, '✅ <b>人机验证通过</b>（30 天内有效，不必反复证明）');
      return;
    }

    const { fails, lockedUntil } = db.recordVerifyFail(userId);
    if (lockedUntil > Date.now()) {
      db.clearChallenge(userId);
      await answer('失败次数过多，已暂时锁定');
      await sendChallenge(ctx);
    } else {
      await answer(verdict === 'mismatch'
        ? `❌ 验证方式不匹配，已换新题（${fails}/${MAX_VERIFY_FAILS}）`
        : `❌ 答错了，自动换一题（${fails}/${MAX_VERIFY_FAILS}）`);
      await sendChallenge(ctx);
    }
  });

  /* ---- 命令 ---- */

  bot.command(['start', 'menu'], async (ctx) => {
    if (ctx.chat.type !== 'private') return;
    if (await ensureVerified(ctx)) await showHome(ctx);
  });

  bot.command('help', async (ctx) => {
    if (ctx.chat.type !== 'private') return;
    db.upsertUser(ctx.from.id, ctx.from.username || '');
    await showPanel(ctx, helpView());
  });

  bot.command('reverify', async (ctx) => {
    if (!isPlatformAdmin(ctx)) return;
    db.resetVerification(ctx.from.id);
    await ctx.reply('🕰 本体，验证状态已重置。来，重新证明一次吧——').catch(() => {});
    await sendChallenge(ctx);
  });

  /* ---- 菜单回调（全部原地编辑） ---- */

  bot.callbackQuery(/^menu:(.+)$/, async (ctx) => {
    const userId = ctx.from.id;
    const action = ctx.match[1];
    await ctx.answerCallbackQuery().catch(() => {});
    if (action === 'help') {
      db.upsertUser(userId, ctx.from.username || '');
      await showPanel(ctx, helpView());
      return;
    }
    if (!(await ensureVerified(ctx))) return;
    const tenant = db.getTenantByOwner(userId);

    if (action === 'home') { awaiting.delete(userId); await showHome(ctx); return; }
    if (action === 'bind' || action === 'replace') {
      if (action === 'bind' && tenant) {
        await showPanel(ctx, myView({ ...views, userId, banner: `你已经有分身 No.${tenant.clone_no} 了，每人只能召唤一个哦。` }));
        return;
      }
      if (action === 'replace' && !tenant) { await showHome(ctx, '你还没有分身呢，先召唤一个吧。'); return; }
      awaiting.set(userId, { mode: action, until: Date.now() + AWAITING_TTL_MS });
      await showPanel(ctx, bindView({ mode: action, tenant }));
      return;
    }
    if (action === 'my') {
      if (!tenant) { await showHome(ctx, '你还没有分身呢，先召唤一个吧。'); return; }
      await showPanel(ctx, myView({ ...views, userId }));
      return;
    }
    if (action === 'stop' && tenant) {
      await supervisor.stop(userId);
      db.setTenantStatus(userId, 'stopped');
      await showPanel(ctx, myView({ ...views, userId, banner: '⏸ 分身已回到影子里休息，数据保留，随时可唤醒。' }));
      return;
    }
    if (action === 'start' && tenant) {
      let plainToken;
      try {
        plainToken = cipher.decrypt(tenant.token_enc);
      } catch {
        db.setTenantStatus(userId, 'error');
        await showPanel(ctx, myView({ ...views, userId, banner: '⚠️ 分身 Token 无法解密，请点击「🔑 更换 Token」重新绑定。' }));
        return;
      }
      db.setTenantStatus(userId, 'running');
      await supervisor.restart(userId, plainToken);
      await showPanel(ctx, myView({ ...views, userId, banner: '▶️ 分身正在苏醒，稍等几秒即可使用。' }));
      return;
    }
    if (action === 'delete' && tenant) {
      await showPanel(ctx, deleteConfirmView(tenant));
      return;
    }
    await showHome(ctx);
  });

  bot.callbackQuery(/^del:(yes|no)$/, async (ctx) => {
    const userId = ctx.from.id;
    await ctx.answerCallbackQuery().catch(() => {});
    if (!(await ensureVerified(ctx))) return;
    if (ctx.match[1] === 'no') {
      await showPanel(ctx, myView({ ...views, userId, banner: '呵呵，舍不得了呢。已取消，分身还在。' })
        || homeView({ ...views, userId }));
      return;
    }
    const tenant = db.getTenantByOwner(userId);
    if (!tenant) { await showHome(ctx, '你还没有分身呢，先召唤一个吧。'); return; }
    await supervisor.stop(userId);
    db.deleteTenant(userId);
    fs.rmSync(supervisor.tenantDir(userId), { recursive: true, force: true });
    await showHome(ctx, `🗑 分身 No.${tenant.clone_no}（@${escapeHtml(tenant.bot_username)}）已消散，数据清除完毕。想再召唤时，随时回来找本体。`);
  });

  /* ---- Token 绑定 ---- */

  function bindRateLimited(userId) {
    const now = Date.now();
    const arr = (bindAttempts.get(userId) || []).filter((t) => now - t < BIND_RATE_WINDOW_MS);
    arr.push(now);
    bindAttempts.set(userId, arr);
    return arr.length > BIND_RATE_MAX;
  }

  // 防误通过编辑消息留下明文 Token
  bot.on('edited_message:text', async (ctx) => {
    if (ctx.chat.type !== 'private') return;
    if (extractToken(ctx.editedMessage?.text)) {
      await ctx.deleteMessage().catch(() => {});
    }
  });

  bot.on('message:text', async (ctx, next) => {
    if (ctx.chat.type !== 'private') return;
    // 命令放行给后面注册的站长命令（/admin 等），否则会被这里吞掉
    if (ctx.message.text.startsWith('/')) return next();
    const userId = ctx.from.id;
    const token = extractToken(ctx.message.text);
    const wait = awaiting.get(userId);
    const waiting = wait && wait.until > Date.now();

    if (!token) {
      if (waiting) {
        await showPanel(ctx, noticeView(
          '🕰 <b>没找到 Token</b>',
          '这条消息里没找到 Token。Token 形如 <code>123456789:AAE…</code>，请把 BotFather 给你的整串发过来。',
          new InlineKeyboard()
            .url('🤖 打开 @BotFather', 'https://t.me/BotFather')
            .text('↩️ 取消', 'menu:home'),
        ));
      } else if (await ensureVerified(ctx)) {
        await showHome(ctx);
      }
      return;
    }

    // 收到 Token 立刻尝试删除原消息，避免留在聊天记录里
    await ctx.deleteMessage().catch(() => {});
    awaiting.delete(userId);
    if (!(await ensureVerified(ctx))) return;

    // 已有分身且未主动进入「更换 Token」流程时，不静默覆盖原分身，避免误操作
    const existing = db.getTenantByOwner(userId);
    if (existing && (!waiting || wait.mode !== 'replace')) {
      await showPanel(ctx, myView({
        ...views,
        userId,
        banner: 'ℹ️ 检测到你发来了 Token（原消息已删）。为防误覆盖现有分身，如需更换请先点下方「🔑 更换 Token」再发。',
      }));
      return;
    }

    if (bindRateLimited(userId)) {
      await showPanel(ctx, noticeView('⏳ <b>太频繁了</b>', '绑定尝试太频繁，请 10 分钟后再试。'));
      return;
    }

    const mode = existing ? 'replace' : 'bind';
    const result = await attemptBind({
      db, cipher, ownerId: userId, token, getMe,
      maxTenants: config.maxTenants, replace: mode === 'replace',
    });
    if (!result.ok) {
      await showPanel(ctx, noticeView(
        '❌ <b>召唤失败</b>',
        escapeHtml(result.message),
        new InlineKeyboard()
          .text('🕰 重新召唤', mode === 'replace' ? 'menu:replace' : 'menu:bind')
          .text('🏠 返回本体', 'menu:home'),
      ));
      return;
    }

    await supervisor.restart(userId, token);
    await showPanel(ctx, myView({
      ...views, userId,
      banner: `✅ <b>召唤成功！分身 No.${result.tenant.clone_no} 已苏醒上线。</b>\n把分身的链接发给访客，访客私聊它、过验证后消息就会转发给你。好好使唤她吧。`,
    }));
  });

  /* ---------------- 平台站长（均限私聊） ---------------- */

  bot.command('admin', async (ctx) => {
    if (!isPlatformAdmin(ctx)) return;
    const tenants = db.listTenants();
    const users = db.listUsers();
    const lines = [
      '🕰 <b>刻刻帝概览</b>',
      SEP,
      `👥 访客 ${users.length} 人 · 分身 ${tenants.length}/${config.maxTenants}`,
      '',
      ...(tenants.length
        ? tenants.map((t) => `🌑 No.${t.clone_no} @${escapeHtml(t.bot_username)} 主人=<code>${t.owner_id}</code> ${tenantStatusLabel(t, supervisor.isRunning(t.owner_id))}`)
        : ['<i>影子之中暂无分身。</i>']),
      '',
      '封禁：/ban &lt;用户ID&gt;　解封：/unban &lt;用户ID&gt;',
      '强制清除并释放名额：/deltenant &lt;用户ID&gt;',
      '重置自己的验证：/reverify',
    ];
    await ctx.reply(lines.join('\n'), { parse_mode: 'HTML', ...NO_PREVIEW });
  });

  bot.command('ban', async (ctx) => {
    if (!isPlatformAdmin(ctx)) return;
    const target = Number(ctx.match?.trim());
    if (!target) { await ctx.reply('用法：/ban <用户ID>'); return; }
    if (target === config.adminId) { await ctx.reply('不能封禁站长本人。'); return; }
    db.setBanned(target, true);
    await supervisor.stop(target);
    if (db.getTenantByOwner(target)) db.setTenantStatus(target, 'stopped');
    await ctx.reply(`已封禁用户 ${target}，其分身已强制休息（如需彻底清数据并释放名额请发 /deltenant ${target}）。`);
  });

  bot.command('unban', async (ctx) => {
    if (!isPlatformAdmin(ctx)) return;
    const target = Number(ctx.match?.trim());
    if (!target) { await ctx.reply('用法：/unban <用户ID>'); return; }
    db.setBanned(target, false);
    await ctx.reply(`已解封用户 ${target}（失败锁定已清，分身需其自行唤醒）。`);
  });

  bot.command('deltenant', async (ctx) => {
    if (!isPlatformAdmin(ctx)) return;
    const target = Number(ctx.match?.trim());
    if (!target) { await ctx.reply('用法：/deltenant <用户ID>'); return; }
    const tenant = db.getTenantByOwner(target);
    if (!tenant) { await ctx.reply(`用户 ${target} 当前没有分身记录。`); return; }
    await supervisor.stop(target);
    db.deleteTenant(target);
    fs.rmSync(supervisor.tenantDir(target), { recursive: true, force: true });
    await ctx.reply(`🗑 已强制清除用户 ${target} 的分身 No.${tenant.clone_no}（@${tenant.bot_username}）及全部数据，名额已释放。`);
  });

  bot.catch((err) => {
    const raw = err.error?.message || err.message || String(err);
    console.error('[host] 处理更新时出错:', redactToken(raw, config.hostBotToken));
  });

  return bot;
}

/** 注册命令菜单：公开命令给所有私聊，站长命令只给站长本人 */
async function setupCommandMenus(bot, adminId) {
  try {
    await bot.api.setMyCommands(
      [
        { command: 'start', description: '本体 · 开始' },
        { command: 'menu', description: '本体面板' },
        { command: 'help', description: '使用说明' },
      ],
      { scope: { type: 'all_private_chats' } },
    );
    if (adminId) {
      await bot.api.setMyCommands(
        [
          { command: 'start', description: '本体 · 开始' },
          { command: 'menu', description: '本体面板' },
          { command: 'help', description: '使用说明' },
          { command: 'admin', description: '刻刻帝概览（站长）' },
          { command: 'reverify', description: '重置我的验证状态（站长实测）' },
          { command: 'ban', description: '封禁用户（站长）' },
          { command: 'unban', description: '解封用户（站长）' },
          { command: 'deltenant', description: '强制清除分身并释放名额（站长）' },
        ],
        { scope: { type: 'chat', chat_id: adminId } },
      );
    }
  } catch (e) {
    console.error('[菜单注册失败]', redactToken(e.description || e.message));
  }
}

module.exports = {
  createHostBot, setupCommandMenus, TRUST_NOTICE,
  homeView, myView, bindView, helpView, deleteConfirmView, noticeView,
  escapeHtml, tenantStatusLabel,
};
