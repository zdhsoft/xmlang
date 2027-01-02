// 轻量词法分析器：把 .xmcpp 源码切成 token（带偏移与行列），跳过注释与字面量内容。
// 仅用于代码补全/悬停/签名提示的本地上下文分析，不替代编译器真正的前端。
'use strict';

// 所有保留关键字（与 compiler/lexer 保持一致）
const KEYWORDS = new Set([
  'module', 'import', 'as', 'from', 'export', 'extern',
  'struct', 'class', 'interface', 'enum', 'type', 'const', 'auto',
  'void', 'bool', 'i8', 'i16', 'i32', 'i64', 'i128',
  'u8', 'u16', 'u32', 'u64', 'u128', 'byte', 'char', 'f64', 'decimal',
  'string', 'buffer', 'int', 'uint', 'array', 'vector', 'map', 'set', 'optional', 'unknown', 'error',
  'nil', 'true', 'false',
  'if', 'else', 'while', 'do', 'for', 'switch', 'case', 'default',
  'break', 'continue', 'out', 'return', 'defer', 'try', 'catch', 'finally', 'throw',
  'this', 'super', 'static', 'public', 'protected', 'private',
  'override', 'virtual', 'final', 'impl', 'init', 'operator', 'where',
  'go', 'chan', 'select', 'reflect', 'nameof',
]);

// 被视为类型关键字/内建类型名的 token 文本
const TYPE_KEYWORDS = new Set([
  'void', 'bool', 'i8', 'i16', 'i32', 'i64', 'i128', 'u8', 'u16', 'u32', 'u64', 'u128',
  'byte', 'char', 'f64', 'decimal', 'string', 'buffer', 'int', 'uint', 'array', 'vector', 'map',
  'set', 'optional', 'unknown', 'error', 'chan', 'auto',
]);

// 注意：>< 位移运算不合并成 << / >>，这样 `vector<vector<i32>>` 的嵌套 `>` 可以直接按单个 token 解析。
const MULTI_OPS = [
  '...', '..=', '..', '::', ':=', '?.', '??', '<-', '->', '.*',
  '==', '!=', '<=', '>=', '&&', '||', '++', '--', '+=', '-=', '*=', '/=', '%=',
  '&=', '|=', '^=',
];

const PUNCT_CHARS = '()[]{}.,;:@#';
const OP_CHARS = '+-*/%&|^~!<>=?';

function isIdentStart(ch) {
  return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch === '_';
}
function isIdentPart(ch) {
  return isIdentStart(ch) || (ch >= '0' && ch <= '9');
}
function isDigit(ch) {
  return ch >= '0' && ch <= '9';
}

/**
 * 词法扫描。返回 { tokens, comments }：
 * - tokens: { text, kind, start, end, line, col }  kind: ident|keyword|number|string|char|template|op|punct
 * - comments: { start, end }（供 hover/补全排除注释区域）
 * 模板字符串 `${...}` 内的表达式会被继续扫描为 token，以便插值内部也能补全。
 */
function tokenize(text) {
  const tokens = [];
  const comments = [];
  const n = text.length;

  // 预计算每行起始偏移，方便 offset -> line/col
  const lineStarts = [0];
  for (let k = 0; k < n; k++) {
    if (text[k] === '\n') lineStarts.push(k + 1);
  }
  function posAt(offset) {
    let lo = 0;
    let hi = lineStarts.length - 1;
    while (lo < hi) {
      const mid = (lo + hi + 1) >> 1;
      if (lineStarts[mid] <= offset) lo = mid;
      else hi = mid - 1;
    }
    return { line: lo + 1, col: offset - lineStarts[lo] + 1 };
  }

  const push = (kind, start, end) => {
    const p = posAt(start);
    tokens.push({ text: text.slice(start, end), kind, start, end, line: p.line, col: p.col });
  };

  let i = 0;
  while (i < n) {
    const ch = text[i];

    // 空白
    if (ch === ' ' || ch === '\t' || ch === '\r' || ch === '\n') { i++; continue; }

    const start = i;

    // 行注释
    if (ch === '/' && text[i + 1] === '/') {
      i += 2;
      while (i < n && text[i] !== '\n') i++;
      comments.push({ start, end: i });
      continue;
    }
    // 块注释
    if (ch === '/' && text[i + 1] === '*') {
      i += 2;
      while (i < n && !(text[i] === '*' && text[i + 1] === '/')) i++;
      i = Math.min(n, i + 2);
      comments.push({ start, end: i });
      continue;
    }
    // 双引号字符串
    if (ch === '"') {
      i++;
      while (i < n && text[i] !== '"' && text[i] !== '\n') {
        if (text[i] === '\\') i++;
        i++;
      }
      if (i < n && text[i] === '"') i++;
      push('string', start, i);
      continue;
    }
    // 字符字面量
    if (ch === "'") {
      i++;
      while (i < n && text[i] !== "'" && text[i] !== '\n') {
        if (text[i] === '\\') i++;
        i++;
      }
      if (i < n && text[i] === "'") i++;
      push('char', start, i);
      continue;
    }
    // 模板字符串 / 字段 tag：扫描字面量片段，并在 `${...}` 内递归扫描表达式
    if (ch === '`') {
      i++;
      let segStart = start;
      while (i < n) {
        const c = text[i];
        if (c === '\\') { i += 2; continue; }
        if (c === '`') { i++; break; }
        if (c === '$' && text[i + 1] === '{') {
          if (segStart < i) push('template', segStart, i);
          i += 2; // skip ${
          const exprStart = i;
          let depth = 1;
          while (i < n && depth > 0) {
            const d = text[i];
            if (d === '{') depth++;
            else if (d === '}') depth--;
            else if (d === '"') {
              i++;
              while (i < n && text[i] !== '"' && text[i] !== '\n') { if (text[i] === '\\') i++; i++; }
              continue;
            } else if (d === "'") {
              i++;
              while (i < n && text[i] !== "'" && text[i] !== '\n') { if (text[i] === '\\') i++; i++; }
              continue;
            }
            if (depth === 0) break;
            i++;
          }
          const exprEnd = Math.min(i, n);
          const saved = i;
          // 递归扫描插值内部的表达式
          scanRange(exprStart, exprEnd);
          i = saved;
          if (i < n && text[i] === '}') i++;
          segStart = i;
          continue;
        }
        i++;
      }
      if (segStart < i) push('template', segStart, i);
      continue;
    }
    // 数字
    if (isDigit(ch)) {
      i++;
      while (i < n) {
        const c = text[i];
        if (isIdentPart(c)) { i++; continue; }
        if (c === '.') {
          if (isDigit(text[i + 1] || '')) { i++; continue; }
          break;
        }
        break;
      }
      push('number', start, i);
      continue;
    }
    // 标识符 / 关键字
    if (isIdentStart(ch)) {
      i++;
      while (i < n && isIdentPart(text[i])) i++;
      const word = text.slice(start, i);
      push(KEYWORDS.has(word) ? 'keyword' : 'ident', start, i);
      continue;
    }
    // 运算符 / 标点（最长匹配）
    let matched = null;
    for (const op of MULTI_OPS) {
      if (text.startsWith(op, i)) { matched = op; break; }
    }
    if (matched) {
      i += matched.length;
      push('op', start, i);
      continue;
    }
    if (PUNCT_CHARS.includes(ch)) {
      i++;
      push('punct', start, i);
      continue;
    }
    if (OP_CHARS.includes(ch)) {
      i++;
      push('op', start, i);
      continue;
    }
    // 其他未知字符（非 ASCII 等）：吞掉避免死循环
    i++;
    push('op', start, i);
  }

  // 递归扫描 [from, to) 区间（用于模板插值内部）
  function scanRange(from, to) {
    const slice = text.slice(from, to);
    const res = tokenize(slice);
    for (const t of res.tokens) {
      const s = t.start + from;
      const e = t.end + from;
      const p = posAt(s);
      tokens.push({ text: text.slice(s, e), kind: t.kind, start: s, end: e, line: p.line, col: p.col });
    }
    for (const c of res.comments) {
      comments.push({ start: c.start + from, end: c.end + from });
    }
  }

  tokens.sort((a, b) => a.start - b.start);
  return { tokens, comments };
}

function isCommentOffset(comments, offset) {
  for (const c of comments) {
    if (offset > c.start && offset < c.end) return true;
  }
  return false;
}

module.exports = { tokenize, isCommentOffset, KEYWORDS, TYPE_KEYWORDS };
