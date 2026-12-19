'use strict';

/**
 * 租户 Token 加密：AES-256-GCM。
 * 密钥由 PLATFORM_SECRET（只存服务器 .env）经 SHA-256 派生为 32 字节。
 * 落库格式：v1.<iv>.<authTag>.<ciphertext>，均为 base64url。
 */

const crypto = require('node:crypto');

function deriveKey(secret) {
  if (!secret || String(secret).length < 16) {
    throw new Error('PLATFORM_SECRET 未设置或太短（至少 16 字符）');
  }
  return crypto.createHash('sha256').update(String(secret), 'utf8').digest();
}

function createCipher(secret) {
  const key = deriveKey(secret);
  return {
    encrypt(plain) {
      const iv = crypto.randomBytes(12);
      const c = crypto.createCipheriv('aes-256-gcm', key, iv);
      const enc = Buffer.concat([c.update(String(plain), 'utf8'), c.final()]);
      const tag = c.getAuthTag();
      return ['v1', iv.toString('base64url'), tag.toString('base64url'), enc.toString('base64url')].join('.');
    },
    decrypt(payload) {
      const parts = String(payload).split('.');
      if (parts.length !== 4 || parts[0] !== 'v1') throw new Error('密文格式不正确');
      const iv = Buffer.from(parts[1], 'base64url');
      const tag = Buffer.from(parts[2], 'base64url');
      const enc = Buffer.from(parts[3], 'base64url');
      const d = crypto.createDecipheriv('aes-256-gcm', key, iv);
      d.setAuthTag(tag);
      return Buffer.concat([d.update(enc), d.final()]).toString('utf8');
    },
  };
}

module.exports = { createCipher, deriveKey };
