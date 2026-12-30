// 类型字符串工具：解析、替换泛型参数、拆分顶层参数等。
'use strict';

// 按顶层分隔符拆分，例如 "string, i32" 或 "map<string, i32>"
function splitTopLevel(str, sep = ',') {
  const out = [];
  let depthAngle = 0;
  let depthParen = 0;
  let depthBracket = 0;
  let depthBrace = 0;
  let cur = '';
  for (let i = 0; i < str.length; i++) {
    const ch = str[i];
    if (ch === '<') depthAngle++;
    else if (ch === '>') depthAngle = Math.max(0, depthAngle - 1);
    else if (ch === '(') depthParen++;
    else if (ch === ')') depthParen = Math.max(0, depthParen - 1);
    else if (ch === '[') depthBracket++;
    else if (ch === ']') depthBracket = Math.max(0, depthBracket - 1);
    else if (ch === '{') depthBrace++;
    else if (ch === '}') depthBrace = Math.max(0, depthBrace - 1);
    const top = depthAngle === 0 && depthParen === 0 && depthBracket === 0 && depthBrace === 0;
    if (ch === sep && top) {
      out.push(cur.trim());
      cur = '';
    } else {
      cur += ch;
    }
  }
  if (cur.trim() !== '' || out.length > 0) out.push(cur.trim());
  return out;
}

// 解析 "vector<i32>" / "map<string, i32>" / "Foo*" / "string?"
function parseTypeString(type) {
  let s = String(type == null ? 'unknown' : type).trim();
  if (!s) return { base: 'unknown', args: [], pointer: false, optional: false };
  const suffix = { pointer: false, optional: false };
  while (s.endsWith('*') || s.endsWith('?')) {
    const c = s[s.length - 1];
    if (c === '*') suffix.pointer = true;
    else suffix.optional = true;
    s = s.slice(0, -1).trim();
  }
  // 函数类型 "(a) -> b" 不展开
  if (s.startsWith('(') || s.startsWith('[')) {
    return { base: s, args: [], pointer: suffix.pointer, optional: suffix.optional };
  }
  const lt = s.indexOf('<');
  if (lt >= 0 && s.endsWith('>')) {
    const base = s.slice(0, lt).trim();
    const inner = s.slice(lt + 1, -1);
    const args = splitTopLevel(inner).filter((x) => x !== '');
    return { base, args, pointer: suffix.pointer, optional: suffix.optional };
  }
  return { base: s, args: [], pointer: suffix.pointer, optional: suffix.optional };
}

function buildTypeString(base, args, suffix = {}) {
  let s = base;
  if (args && args.length) s += '<' + args.join(', ') + '>';
  if (suffix.optional) s += '?';
  if (suffix.pointer) s += '*';
  return s;
}

// 对类型字符串中的类型参数做替换，例如 substituteType('vector<T>', {T:'i32'}) => 'vector<i32>'
function substituteType(type, map) {
  if (!type || !map || Object.keys(map).length === 0) return type || 'unknown';
  const parsed = parseTypeString(type);
  // 不处理函数类型内部的替换（少见）
  const base = Object.prototype.hasOwnProperty.call(map, parsed.base) ? map[parsed.base] : parsed.base;
  if (Object.prototype.hasOwnProperty.call(map, parsed.base)) {
    // 映射值为完整类型时，保留外层指针/可选后缀
    return buildTypeString(base, [], { pointer: parsed.pointer, optional: parsed.optional });
  }
  if (parsed.args.length) {
    const args = parsed.args.map((a) => substituteType(a, map));
    return buildTypeString(base, args, { pointer: parsed.pointer, optional: parsed.optional });
  }
  return type;
}

function isOptionalLike(type) {
  const p = parseTypeString(type);
  return p.base === 'optional' || p.optional;
}

function unwrapOptional(type) {
  const p = parseTypeString(type);
  if (p.base === 'optional' && p.args.length === 1) return p.args[0];
  if (p.optional) return buildTypeString(p.base, p.args, { pointer: p.pointer });
  return type;
}

function isGenericType(type) {
  const p = parseTypeString(type);
  return p.args.length > 0;
}

function baseTypeName(type) {
  const p = parseTypeString(type);
  return p.base;
}

module.exports = {
  splitTopLevel,
  parseTypeString,
  buildTypeString,
  substituteType,
  isOptionalLike,
  unwrapOptional,
  isGenericType,
  baseTypeName,
};
