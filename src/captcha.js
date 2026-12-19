'use strict';

/**
 * 本体人机验证：算术 + 表情找图两题型 mix 混合。
 *
 *  - math    算术题：四选一，答错自动换题
 *  - emoji   表情找图：从 6 个表情里点出指定的那个（视觉型）
 *
 * 不设蜜罐陷阱按钮：太明显，脚本一眼看穿，只会误伤真人。
 * 本模块只负责出题与判答（纯函数，rand 可注入）；状态存取在 db.js，
 * 答错计数/锁定/封禁的口径在 host.js + db.js。
 */

const KINDS = ['math', 'emoji'];
const EMOJI_POOL = ['🐶', '🐱', '🦊', '🐻', '🐼', '🐨', '🐯', '🦁', '🐮', '🐷', '🐸', '🐵', '🐰', '🐺', '🦝', '🐴', '🐔', '🐧'];

function shuffle(arr, rand) {
  const a = [...arr];
  for (let i = a.length - 1; i > 0; i--) {
    const j = Math.floor(rand() * (i + 1));
    [a[i], a[j]] = [a[j], a[i]];
  }
  return a;
}

const HEADER = '🕰 <b>本体的人机验证</b>\n━━━━━━━━━━━━━━';

function mathChallenge(rand) {
  const ri = (n) => Math.floor(rand() * n);
  const gen = [
    () => { const a = 1 + ri(19), b = 1 + ri(19); return { q: `${a} + ${b}`, ans: a + b }; },
    () => { const a = 5 + ri(15), b = 1 + ri(a - 1); return { q: `${a} − ${b}`, ans: a - b }; },
    () => { const a = 2 + ri(8), b = 2 + ri(8); return { q: `${a} × ${b}`, ans: a * b }; },
  ][ri(3)]();
  const opts = new Set([gen.ans]);
  for (let t = 0; opts.size < 4 && t < 50; t++) {
    const delta = ri(11) - 5; // -5..5
    const cand = delta === 0 ? gen.ans + 1 + ri(5) : gen.ans + delta;
    if (cand > 0) opts.add(cand);
  }
  const arr = shuffle([...opts], rand);
  return {
    kind: 'math',
    answer: String(gen.ans),
    text: [
      HEADER,
      '',
      '🧮 <b>算术试炼</b>',
      '',
      '请计算并点击正确结果：',
      '',
      `　　　<b>${gen.q} = ?</b>`,
    ].join('\n'),
    keyboard: [
      arr.slice(0, 2).map((v) => ({ text: String(v), callback_data: `vf:m:${v}` })),
      arr.slice(2, 4).map((v) => ({ text: String(v), callback_data: `vf:m:${v}` })),
    ],
  };
}

function emojiChallenge(rand) {
  const ri = (n) => Math.floor(rand() * n);
  const chosen = shuffle(EMOJI_POOL, rand).slice(0, 6);
  const ti = ri(6);
  return {
    kind: 'emoji',
    answer: String(ti),
    text: [
      HEADER,
      '',
      '👀 <b>看图找一找</b>',
      '',
      `下面有 6 个表情，点击其中的 <b>${chosen[ti]}</b>：`,
    ].join('\n'),
    keyboard: [
      chosen.slice(0, 3).map((e, i) => ({ text: e, callback_data: `vf:e:${i}` })),
      chosen.slice(3, 6).map((e, i) => ({ text: e, callback_data: `vf:e:${i + 3}` })),
    ],
  };
}

/**
 * 出一道题。opts.kind 指定题型（测试用），缺省 mix 随机。
 * 返回 { kind, answer, text(HTML), keyboard(行数组) }，
 * 键盘底部带 🔄 换一题。
 */
function buildChallenge({ kind, rand = Math.random } = {}) {
  const k = KINDS.includes(kind) ? kind : KINDS[Math.floor(rand() * KINDS.length)];
  const c = k === 'math' ? mathChallenge(rand) : emojiChallenge(rand);
  c.keyboard.push([{ text: '🔄 换一题', callback_data: 'vf:skip' }]);
  return c;
}

/**
 * 判答。challenge 为 { kind, answer }（当前题），data 为回调数据。
 * 返回 'ok' | 'wrong' | 'mismatch' | 'skip'
 * mismatch = 回调与当前题型不符（伪造回调，如 math 题发 vf:ok）。
 */
function judgeChallenge(challenge, data) {
  if (data === 'vf:skip') return 'skip';
  if (!challenge) return 'mismatch';
  if (data === 'vf:ok' || data === 'vf:trap') return 'mismatch';
  if (data.startsWith('vf:m:')) {
    if (challenge.kind !== 'math') return 'mismatch';
    return data.slice(5) === String(challenge.answer) ? 'ok' : 'wrong';
  }
  if (data.startsWith('vf:e:')) {
    if (challenge.kind !== 'emoji') return 'mismatch';
    return data.slice(5) === String(challenge.answer) ? 'ok' : 'wrong';
  }
  return 'mismatch';
}

/* ---- 旧接口兼容（算术题） ---- */
function makeChallenge(rand = Math.random) {
  const c = mathChallenge(rand);
  const options = c.keyboard.flat().map((b) => Number(b.text));
  const q = c.text.match(/<b>(.+ = \?)<\/b>/)?.[1] || '';
  return { question: q, answer: Number(c.answer), options };
}
function checkAnswer(challenge, picked) {
  return challenge != null && Number(picked) === challenge.answer;
}

module.exports = {
  buildChallenge, judgeChallenge, makeChallenge, checkAnswer,
  KINDS, EMOJI_POOL,
};
