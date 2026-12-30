// 作用域与类型推断：为表达式补全、成员访问、悬停与签名帮助提供上下文环境。
//
// 核心思路：按 token 位置找到最近的花括号作用域链，收集其中的局部变量/参数；
// 对 `obj.` / `obj->` / `obj?.` 的接收者表达式做轻量静态类型推断，
// 用于解析其成员（内建容器方法、标准库类方法、用户类/结构体字段与方法）。
'use strict';

const typeUtils = require('./typeUtils');
const builtins = require('./builtins');
const parserLib = require('./parser');
const wsLib = require('./workspace');

const K = builtins.K;

// 在给定 token 列表中向左匹配开括号对应的闭括号位置
function findOpenForClose(model, closeIdx) {
  if (!model || !model.tokens) return -1;
  // 优先用事先算好的配对
  if (model.matchOpen) {
    // computeMatches 返回的 matchOpen[close] 实际命名为 matchOpen 但存的是对应开括号索引?
    // parser.computeMatches 返回 { matchOpen, matchClose }：matchOpen[i] 是开括号 i 的闭括号；
    // matchClose[i] 是闭括号 i 的开括号。
  }
  const tokens = model.tokens;
  const want = tokens[closeIdx] && tokens[closeIdx].text;
  const map = { ')': '(', ']': '[', '}': '{' };
  const openChar = map[want];
  if (!openChar) return -1;
  let depth = 0;
  for (let i = closeIdx; i >= 0; i--) {
    const x = tokens[i].text;
    if (x === want) depth++;
    else if (x === openChar) {
      depth--;
      if (depth === 0) return i;
    }
  }
  return -1;
}

function findClosingFromOpen(model, openIdx) {
  const tokens = model.tokens;
  const openChar = tokens[openIdx] && tokens[openIdx].text;
  const map = { '(': ')', '[': ']', '{': '}' };
  const closeChar = map[openChar];
  if (!closeChar) return -1;
  let depth = 0;
  for (let i = openIdx; i < tokens.length; i++) {
    const x = tokens[i].text;
    if (x === openChar) depth++;
    else if (x === closeChar) {
      depth--;
      if (depth === 0) return i;
    }
  }
  return -1;
}

// 从位置 offset 逐 token 向左回溯，找到 token 索引（<= 最后一个 end <= offset 的 token）
function tokenIndexBeforeOffset(model, offset) {
  const tokens = model.tokens;
  let lo = 0;
  let hi = tokens.length;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (tokens[mid].end <= offset) lo = mid + 1;
    else hi = mid;
  }
  return lo - 1;
}

// 返回 offset 所在的、位于 token 间隙中的前一个 token 索引（会跳过空白）
function prevTokenIndexBefore(model, offset) {
  return tokenIndexBeforeOffset(model, offset);
}

/**
 * 解析 offset 处所在的作用域链，返回 {
 *   scopes: [{ openIdx, closeIdx, inHeader }], // 从内到外
 *   braceDepth
 * }
 */
function computeScopeChain(model, offset) {
  const tokens = model.tokens;
  const last = tokenIndexBeforeOffset(model, offset);
  const stack = [];
  for (let i = 0; i <= last; i++) {
    const x = tokens[i].text;
    if (x === '{' || x === '(' || x === '[') {
      stack.push({ openIdx: i, closeIdx: -1, char: x });
    } else if (x === '}' || x === ')' || x === ']') {
      const want = { '}': '{', ')': '(', ']': '[' }[x];
      if (stack.length && stack[stack.length - 1].char === want) stack.pop();
    }
  }
  const openIndices = stack.map((s) => s.openIdx);
  return { openIndices, last };
}

/**
 * 找出包含 offset 的所有函数/方法/lambda 体，用于收集参数。
 * 返回从内到外排列的“函数体”列表：{ fn, bodyOpenIdx, bodyCloseIdx, kind }
 */
function findEnclosingFunctions(model, offset) {
  const out = [];
  // 普通/方法函数
  for (const fd of model.functions || []) {
    if (fd.bodyStart == null || fd.bodyEnd == null) continue;
    if (offset > fd.bodyStart && offset <= fd.bodyEnd) {
      out.push({ kind: 'function', fn: fd, start: fd.bodyStart, end: fd.bodyEnd });
    }
  }
  for (const t of model.types.values()) {
    for (const m of t.methods || []) {
      if (m.bodyStart != null && offset > m.bodyStart && offset <= m.bodyEnd) {
        out.push({ kind: 'method', fn: m, type: t, start: m.bodyStart, end: m.bodyEnd });
      }
    }
    for (const c of t.constructors || []) {
      if (c.bodyStart != null && offset > c.bodyStart && offset <= c.bodyEnd) {
        out.push({ kind: 'constructor', fn: c, type: t, start: c.bodyStart, end: c.bodyEnd });
      }
    }
    for (const f of t.fields || []) {
      // 字段初始化表达式（可在 ANY 位置）忽略，暂不处理
    }
  }
  // lambda：用括号配对识别 body { ... }
  for (const lam of model.lambdas || []) {
    if (offset > lam.bodyStart && offset <= lam.bodyEnd) {
      out.push({ kind: 'lambda', lambda: lam, start: lam.bodyStart, end: lam.bodyEnd });
    }
  }
  // 内层范围更小者优先
  out.sort((a, b) => (b.start - a.start));
  return out;
}

// 找到 offset 所在的最内层普通语句块 { ... }
function enclosingStatementBlocks(model, offset) {
  const tokens = model.tokens;
  const last = tokenIndexBeforeOffset(model, offset);
  const blocks = [];
  const stack = [];
  for (let i = 0; i <= last; i++) {
    const x = tokens[i].text;
    if (x === '{') {
      stack.push(i);
    } else if (x === '}') {
      if (stack.length) stack.pop();
    }
  }
  // stack 中每个开括号就对应一个包含 offset 的块（按外到内）
  for (let k = stack.length - 1; k >= 0; k--) {
    const openIdx = stack[k];
    const closeIdx = findClosingFromOpen(model, openIdx);
    blocks.push({ openIdx, closeIdx, startOffset: tokens[openIdx].start });
  }
  return blocks;
}

// 扫描声明语句，收集局部变量（在块的 token 范围 [openIdx+1, offsetTokenIndex] 内）
function collectBlockVars(model, startIdx, endIdx) {
  const tokens = model.tokens;
  const out = [];
  const text = model.text;
  let i = startIdx;
  while (i <= endIdx && i < tokens.length) {
    const t = tokens[i];
    if (t.text === ';' || t.text === '{' || t.text === '}' || t.text === '(' || t.text === ')') {
      i++;
      continue;
    }
    // 尝试匹配： [const] Type name (=|:|=|{|;) 或 auto name [: Type] = 或 name := expr 或 auto [a,b] =
    const candidates = [];
    let j = i;

    // 短声明 name := expr
    if (tokens[j].kind === 'ident' && tokens[j + 1] && tokens[j + 1].text === ':=') {
      candidates.push({ kind: 'short', name: tokens[j].text, nameTok: tokens[j], type: null, initStart: j + 2 });
    }

    // auto name / auto name: Type
    if (tokens[j].text === 'auto') {
      let k = j + 1;
      if (tokens[k] && tokens[k].text === '[') {
        // auto [a, b, ...] = expr;
        const close = findClosingFromOpen(model, k);
        if (close > 0) {
          const names = [];
          for (let p = k + 1; p < close; p++) {
            if (tokens[p].kind === 'ident') names.push(tokens[p].text);
          }
          let type = null;
          let m = close + 1;
          if (tokens[m] && tokens[m].text === ':') {
            const tr = parserLib.parseTypeRef(tokens, m + 1, tokens.length);
            if (tr) { type = tr.type; m = tr.next; }
          }
          let initStart = null;
          if (tokens[m] && tokens[m].text === '=') {
            initStart = m + 1;
          } else if (tokens[m] && tokens[m].text === '{') {
            initStart = m;
          }
          // 通过解析右侧表达式判断解构类型
          const initExprEnd = findExprEndFrom(tokens, initStart, tokens.length);
          const initType = initStart != null ? inferTypeRange(model, initStart, initExprEnd) : null;
          const elemTypes = destructureTypes(initType, names.length);
          for (let p = 0; p < names.length; p++) {
            out.push({
              name: names[p],
              type: elemTypes[p] || null,
              kind: 'variable',
              nameRange: null,
              declOffset: tokens[k].start,
              doc: '',
            });
          }
          i = Math.max(i + 1, initExprEnd);
          continue;
        }
      }
      if (tokens[k] && tokens[k].kind === 'ident') {
        let type = null;
        let m = k + 1;
        if (tokens[m] && tokens[m].text === ':') {
          const tr = parserLib.parseTypeRef(tokens, m + 1, tokens.length);
          if (tr) { type = tr.type; m = tr.next; }
        }
        let initStart = null;
        if (tokens[m] && (tokens[m].text === '=' || tokens[m].text === '{')) {
          initStart = tokens[m].text === '=' ? m + 1 : m;
        }
        candidates.push({ kind: 'auto', name: tokens[k].text, nameTok: tokens[k], type, initStart });
      }
    }

    // const Type name ... / Type name ...
    if (tokens[j].text === 'const' || tokens[j].kind === 'ident' || tokens[j].kind === 'keyword' || (tokens[j].text && parserLib.parseTypeRef && false)) {
      // 跳过修饰符
      let k = j;
      if (tokens[k].text === 'const') k++;
      const tr = parserLib.parseTypeRef(tokens, k, tokens.length);
      if (tr && tokens[tr.next] && tokens[tr.next].kind === 'ident') {
        const nameTok = tokens[tr.next];
        const after = tokens[tr.next + 1];
        // 排除函数调用/表达式：若类型后直接跟 ident 且再后面是 (= ; { , ==) 之类
        if (after && (after.text === '=' || after.text === ';' || after.text === '{' || after.text === ',' || after.text === ':')) {
          let m = tr.next + 1;
          let initStart = null;
          if (tokens[m] && tokens[m].text === '=') initStart = m + 1;
          else if (tokens[m] && tokens[m].text === '{') initStart = m;
          if (tokens[m] && tokens[m].text === ':') {
            // `Type x: expr` 不合法；但 `auto x: T` 已处理
          }
          candidates.push({ kind: 'typed', name: nameTok.text, nameTok, type: tr.type === 'auto' ? null : tr.type, initStart });
        } else if (after && tokens[tr.next].text !== '(') {
          // 例如 `i32 count = 0, total = 0;` 已在上面覆盖；无初始化也允许
          if (after && (after.text === ';')) {
            candidates.push({ kind: 'typed', name: nameTok.text, nameTok, type: tr.type, initStart: null });
          }
        }
      }
    }

    // for (auto x : container) 中的循环变量（语法不同：: 而不是 =）
    // 这里不单独处理，交给 forSyntax 分支：Type name : expr

    if (candidates.length) {
      for (const c of candidates) {
        // 计算初始化表达式范围以推断 auto 类型
        let inferred = c.type;
        if (!inferred && c.initStart != null) {
          const exprEnd = findExprEndFrom(tokens, c.initStart, tokens.length);
          inferred = inferTypeRange(model, c.initStart, exprEnd);
        }
        if (!inferred) inferred = 'unknown';
        out.push({
          name: c.name,
          type: inferred,
          kind: /^[A-Z]/.test(c.name) && (inferred === 'unknown') ? 'variable' : 'variable',
          nameRange: c.nameTok ? { start: c.nameTok.start, end: c.nameTok.end } : null,
          declOffset: c.nameTok ? c.nameTok.start : 0,
          doc: parserLib.docCommentBefore(model.text, c.nameTok ? c.nameTok.line : 0),
        });
      }
      // 跳过该声明的剩余部分，避免把初始化表达式里的 token 再当声明
      // 小心：必须在初始化表达式中捕获 lambda 等，不影响变量收集（lambda 体由后续块处理）
      let nextIdx = i + 1;
      // 找到该语句结束的分号（深度 0）或者到块的结尾
      let p = i + 1;
      let depthParen = 0;
      let depthBrace = 0;
      let depthBracket = 0;
      while (p <= endIdx && p < tokens.length) {
        const x = tokens[p].text;
        if (x === '(') depthParen++;
        else if (x === ')') depthParen = Math.max(0, depthParen - 1);
        else if (x === '{') depthBrace++;
        else if (x === '}') {
          if (depthBrace === 0) break;
          depthBrace--;
        } else if (x === '[') depthBracket++;
        else if (x === ']') depthBracket = Math.max(0, depthBracket - 1);
        if (x === ';' && depthParen === 0 && depthBrace === 0 && depthBracket === 0) { p++; break; }
        p++;
      }
      nextIdx = p;
      i = Math.max(i + 1, nextIdx);
      continue;
    }

    // for (auto x : iterable) / catch (Type e)
    const loopVar = tryParseLoopVar(model, i, endIdx);
    if (loopVar) {
      out.push(loopVar.varInfo);
      i = Math.max(i + 1, loopVar.next);
      continue;
    }

    // lambda 参数由函数/lambda 作用域处理，这里直接推进
    // 跳过普通标识符，避免死循环
    if (tokens[i].kind === 'email') { /* no-op */ }
    i++;
  }
  return out;
}

// 尝试解析 `for (Type name : iterable)` 或 `catch (Type name)` 中的变量
function tryParseLoopVar(model, i, endIdx) {
  const tokens = model.tokens;
  const t = tokens[i];
  if (t.text !== 'for' && t.text !== 'catch') return null;
  if (!tokens[i + 1] || tokens[i + 1].text !== '(') return null;
  const open = i + 1;
  const close = findClosingFromOpen(model, open);
  if (close < 0 || close > endIdx) return null;
  // 检查是否有 : 分隔的 foreach
  let colonPos = -1;
  for (let p = open + 1; p < close; p++) {
    if (tokens[p].text === ':' && (tokens[p - 1] && (tokens[p - 1].kind === 'ident'))) {
      colonPos = p;
      break;
    }
  }
  // for (auto x : container)
  if (t.text === 'for' && colonPos > 0) {
    // 解析冒号左侧的声明
    const leftStart = open + 1;
    let name = null;
    let nameTok = null;
    let declaredType = null;
    let p = leftStart;
    if (tokens[p] && tokens[p].text === 'auto') {
      p++;
      if (tokens[p] && tokens[p].kind === 'ident') { nameTok = tokens[p]; name = tokens[p].text; }
    } else {
      const tr = parserLib.parseTypeRef(tokens, p, colonPos);
      if (tr && tokens[tr.next] && tokens[tr.next].kind === 'ident') {
        declaredType = tr.type;
        nameTok = tokens[tr.next];
        name = nameTok.text;
      }
    }
    if (!name) return null;
    let type = declaredType;
    if (!type) {
      const iterEnd = close;
      const iterType = inferTypeRange(model, colonPos + 1, iterEnd);
      type = elementTypeOf(iterType) || 'unknown';
    }
    const v = {
      name,
      type,
      kind: 'variable',
      nameRange: nameTok ? { start: nameTok.start, end: nameTok.end } : null,
      declOffset: nameTok ? nameTok.start : tokens[open].start,
      doc: '',
    };
    // 循环体不跳过，交给主扫描继续处理
    return { varInfo: v, next: open + 1 };
  }
  if (t.text === 'catch' && tokens[open + 1]) {
    // catch (Type name) 或 catch (...)
    let p = open + 1;
    if (tokens[p].text === '...') return null;
    const tr = parserLib.parseTypeRef(tokens, p, close);
    if (tr && tokens[tr.next] && tokens[tr.next].kind === 'ident') {
      const nameTok = tokens[tr.next];
      const v = {
        name: nameTok.text,
        type: tr.type,
        kind: 'variable',
        nameRange: { start: nameTok.start, end: nameTok.end },
        declOffset: nameTok.start,
        doc: '',
      };
      return { varInfo: v, next: open + 1 };
    }
    // catch (e) 简写
    if (tokens[p].kind === 'ident') {
      const nameTok = tokens[p];
      const v = {
        name: nameTok.text,
        type: 'unknown',
        kind: 'variable',
        nameRange: { start: nameTok.start, end: nameTok.end },
        declOffset: nameTok.start,
        doc: '',
      };
      return { varInfo: v, next: open + 1 };
    }
  }
  return null;
}

// 找到从 start 开始的表达式的结束 token 索引（不含）
function findExprEndFrom(tokens, start, limit) {
  if (start == null || start < 0) return start || 0;
  if (limit == null) limit = tokens.length;
  let i = start;
  let depth = 0;
  while (i < limit) {
    const x = tokens[i].text;
    if (x === '(' || x === '[' || x === '{') {
      if (depth === 0 && x === '{' && i > start && !isInitListContext(tokens, i)) {
        // 普通块开始，不是初始化列表 → 表达式结束
        break;
      }
      depth++;
      i++;
      continue;
    }
    if (x === ')' || x === ']' || x === '}') {
      if (depth === 0) break;
      depth--;
      i++;
      continue;
    }
    if (depth === 0 && (x === ';' || x === ',')) break;
    i++;
  }
  return i;
}

function isInitListContext(tokens, braceIdx) {
  const prev = tokens[braceIdx - 1];
  if (!prev) return false;
  if (prev.text === '=' || prev.text === ':' || prev.text === ',' || prev.text === '(' || prev.text === '{' || prev.text === '[') return true;
  // 类型构造 `T{...}`：prev 是类型名或 `>`
  if (prev.kind === 'ident' || prev.text === '>' || parserLib.TYPE_KEYWORDS.has(prev.text)) return true;
  return false;
}

function isBlockOpenBrace(tokens, braceIdx) {
  // 粗略判断 { 是语句块还是初始化列表
  return !isInitListContext(tokens, braceIdx);
}

// 防止 collectLocalVars ↔ inferTypeRange 互相递归（类型推断内部解析标识符时会查询局部变量）
let collectLocalVarsDepth = 0;

// 收集某位置所有可见局部变量（由内到外）
function collectLocalVars(model, offset) {
  if (collectLocalVarsDepth > 2) return [];
  collectLocalVarsDepth++;
  try {
    return collectLocalVarsInner(model, offset);
  } finally {
    collectLocalVarsDepth--;
  }
}

function collectLocalVarsInner(model, offset) {
  const result = [];
  const seen = new Set();
  const add = (v) => {
    if (!v || !v.name) return;
    if (seen.has(v.name)) return;
    seen.add(v.name);
    result.push(v);
  };

  // 最内层函数/lambda 参数
  const fnScopes = findEnclosingFunctions(model, offset);
  let innermostFn = fnScopes[0] || null;
  if (innermostFn) {
    if (innermostFn.fn) {
      for (const p of innermostFn.fn.params || []) {
        add({
          name: p.name || 'arg',
          type: p.variadic ? 'unknown' : (p.type || 'unknown'),
          kind: 'variable',
          param: true,
          nameRange: null,
          declOffset: 0,
          doc: '',
        });
      }
      // this
      if (innermostFn.type && innerThisType(innermostFn)) {
        const selfType = computeThisType(model, innermostFn);
        if (selfType) {
          add({
            name: 'this',
            type: selfType,
            kind: 'variable',
            isThis: true,
            nameRange: null,
            declOffset: 0,
            doc: `当前对象（${selfType}）`,
          });
        }
      }
    } else if (innermostFn.lambda) {
      for (const p of innermostFn.lambda.params || []) {
        add({
          name: p.name || 'arg',
          type: p.variadic ? 'unknown' : (p.type || 'unknown'),
          kind: 'variable',
          param: true,
          nameRange: null,
          declOffset: 0,
          doc: '',
        });
      }
    }
  }

  // 普通 {} 块（从内到外）
  const blocks = enclosingStatementBlocks(model, offset);
  for (const b of blocks) {
    const endIdx = tokenIndexBeforeOffset(model, offset);
    const vars = collectBlockVars(model, b.openIdx + 1, Math.min(endIdx, b.closeIdx >= 0 ? b.closeIdx : endIdx));
    // 外层块先加入，内层块覆盖外层（同一块内靠前的声明先加入）
    for (const v of vars) add(v);
  }
  // for (init; cond; step) 中声明的变量
  return result;
}

function innerThisType(scope) {
  return !!(scope && scope.type && !(scope.fn && scope.fn.static));
}

function computeThisType(model, scope) {
  if (!scope || !scope.type) return null;
  return scope.type.name;
}

// ---------------------------------------------------------------------------
// 表达式类型推断（轻量）
// ---------------------------------------------------------------------------

const PRIMITIVE_LITERAL_TYPES = {
  true: 'bool', false: 'bool', nil: 'nil',
};

/**
 * 推断 [start, end) 区间 token 表达式的类型（尽量准确，失败返回 'unknown' 或 null）。
 */
function inferTypeRange(model, start, end) {
  if (start == null || start < 0 || end == null || start >= end) return null;
  try {
    const r = inferExpr(model, start, end, 0);
    return r ? r.type : null;
  } catch (_) {
    return null;
  }
}

// 去掉包裹的外层括号/多余 token，并从右向左解析成员/调用链
function inferExpr(model, start, end, depthGuard) {
  if (depthGuard > 12) return null;
  const tokens = model.tokens;
  const text = model.text;
  // 去掉开头的多余 token（如 `return`、`await`）
  while (start < end) {
    const x = tokens[start].text;
    if (x === 'return' || x === 'throw' || x === 'defer' || x === 'yield') { start++; continue; }
    if (x === 'await') {
      const inner = inferExpr(model, start + 1, end, depthGuard + 1);
      if (inner) {
        const p = typeUtils.parseTypeString(inner.type);
        if (p.base === 'Promise' && p.args.length) return { type: p.args[0] === 'void' ? 'void' : p.args[0] };
      }
      return inner;
    }
    if (x === '!') { return { type: 'bool' }; }
    if (x === '&') {
      const inner = inferExpr(model, start + 1, end, depthGuard + 1);
      if (inner) return { type: `${inner.type}*` };
      return null;
    }
    if (x === '*') {
      const inner = inferExpr(model, start + 1, end, depthGuard + 1);
      if (inner) {
        const p = typeUtils.parseTypeString(inner.type);
        if (p.pointer) return { type: typeUtils.buildTypeString(p.base, p.args, { optional: p.optional }) };
      }
      return inner;
    }
    if (x === '?') {
      const inner = inferExpr(model, start, end, depthGuard + 1);
      return inner ? { type: typeUtils.isOptionalLike(inner.type) ? inner.type : `optional<${inner.type}>` } : null;
    }
    if (x === '++' || x === '--' || x === '+' || x === '-' || x === '~') {
      const inner = inferExpr(model, start + 1, end, depthGuard + 1);
      return inner;
    }
    break;
  }
  if (start >= end) return null;

  // 若整个表达式被括号包裹，剥掉
  if (tokens[start].text === '(') {
    const close = findClosingFromOpen(model, start);
    if (close === end - 1) return inferExpr(model, start + 1, close, depthGuard + 1);
  }

  // 处理最外层三元/二元：找到最低优先级的运算符（顶层）
  const topOps = findTopLevelOps(tokens, start, end);
  if (topOps.has('??') || topOps.has('?')) {
    // 取右侧默认值分支的类型，若不存在则取左侧
    const q = topOps.get('?');
    if (q) {
      const colon = findTopLevelText(tokens, q + 1, end, ':');
      if (colon > 0) {
        const t = inferExpr(model, q + 1, colon, depthGuard + 1);
        return t;
      }
    }
  }
  if (topOps.has('||') || topOps.has('&&') || topOps.has('==') || topOps.has('!=') ||
      topOps.has('<') || topOps.has('>') || topOps.has('<=') || topOps.has('>=') ||
      topOps.has('in')) {
    return { type: 'bool' };
  }
  if (topOps.has('..') || topOps.has('..=')) {
    return { type: 'range' };
  }
  // 字符串拼接 / 算术 / 位运算
  const arith = ['+', '-', '*', '/', '%', '&', '|', '^', '<<', '>>'];
  for (let k = arith.length - 1; k >= 0; k--) {
    const op = arith[k];
    if (topOps.has(op)) {
      const idx = topOps.get(op);
      const l = inferExpr(model, start, idx, depthGuard + 1);
      const r = inferExpr(model, idx + 1, end, depthGuard + 1);
      if (op === '+') {
        if ((l && l.type === 'string') || (r && r.type === 'string')) return { type: 'string' };
      }
      if (op === '+' && l && r && l.type === r.type) return { type: l.type };
      if (l && r) {
        // 数值提升：取“更宽”的一个
        if (l.type === 'f64' || r.type === 'f64') return { type: 'f64' };
        if (l.type && l.type.startsWith('u')) {
          if (r.type && r.type.startsWith('u')) return { type: widerInt(l.type, r.type) };
        }
        if (l.type && l.type.startsWith('i') && r.type && r.type.startsWith('i')) return { type: widerInt(l.type, r.type) };
        return { type: l.type || r.type };
      }
      return l || r;
    }
  }
  // 赋值/声明符号不应出现在纯表达式范围中
  if (topOps.has('=') || topOps.has(':=')) {
    const idx = topOps.get('=') != null ? topOps.get('=') : topOps.get(':=');
    return inferExpr(model, idx + 1, end, depthGuard + 1);
  }

  // 现在处理后缀链：从右往左找成员访问/调用/索引
  return inferPostfix(model, start, end, depthGuard);
}

function widerInt(a, b) {
  const order = ['i8', 'i16', 'i32', 'i64', 'i128', 'u8', 'u16', 'u32', 'u64', 'u128'];
  const ia = order.indexOf(a), ib = order.indexOf(b);
  if (ia < 0 || ib < 0) return a;
  const ua = ia >= 5, ub = ib >= 5;
  const ra = ua ? ia - 5 : ia;
  const rb = ub ? ib - 5 : ib;
  const r = Math.max(ra, rb);
  return (ua || ub ? order[5 + r] : order[r]);
}

// 找到顶层运算符（不在括号内）的位置，返回 Map<op, index>（取第一个出现）
function findTopLevelOps(tokens, start, end) {
  const map = new Map();
  let depth = 0;
  for (let i = start; i < end; i++) {
    const x = tokens[i].text;
    if (x === '(' || x === '[' || x === '{') { depth++; continue; }
    if (x === ')' || x === ']' || x === '}') { depth = Math.max(0, depth - 1); continue; }
    if (depth !== 0) continue;
    if (x === '?' && tokens[i + 1] && (tokens[i + 1].text === '.' || tokens[i + 1].text === ':' || tokens[i + 1].text === '?') ) {
      // 可选链/空合并
      if (tokens[i + 1].text === '.') continue;
    }
    if (x === '?' && tokens[i + 1] && (tokens[i + 1].kind === 'ident' || tokens[i + 1].text === '(')) {
      // 可能是 ?: 三元或后缀 ? 可选标记；靠前面是否有 ? 配对判断
      if (!map.has('?')) map.set('?', i);
      continue;
    }
    if (x === '<') {
      // 泛型实参标记：Ident<...> 后紧跟 `.` / `(` / `{` / `,` / `)` / 结束，不是比较运算
      const prev = tokens[i - 1];
      const isGenericName = prev && (prev.kind === 'ident' || prev.kind === 'keyword' || builtins.TYPE_MAP.has(prev.text) || prev.text === '>');
      if (isGenericName) {
        const closeAng = matchAngle(tokens, i, end);
        if (closeAng > 0) {
          const after = tokens[closeAng];
          if (!after || after.text === '.' || after.text === '?.' || after.text === '->' || after.text === '(' ||
              after.text === '{' || after.text === ',' || after.text === ')' || after.text === ';' || after.text === '>') {
            // 跳过整段泛型参数
            for (let q = i; q < closeAng; q++) {
              const y = tokens[q].text;
              if (y === '(' || y === '[' || y === '{') depth++;
              else if (y === ')' || y === ']' || y === '}') depth = Math.max(0, depth - 1);
            }
            i = closeAng - 1;
            continue;
          }
        }
      }
    }
    if (x === '=' || x === ':=' || x === '==' || x === '!=' || x === '<' || x === '>' || x === '<=' || x === '>=' ||
        x === '&&' || x === '||' || x === '??' || x === '..' || x === '..=' || x === '<=>') {
      if (!map.has(x)) map.set(x, i);
      continue;
    }
    if ('+-*/%&|^'.includes(x) && x.length === 1 && !map.has(x)) {
      // 排除一元正负号（位于表达式开头或在运算符/左括号之后）
      const prev = tokens[i - 1];
      const isUnary = (x === '+' || x === '-') && (i === start || (prev && ['(', '[', '{', ',', '=', ':=', ':', '?', '&&', '||', '??', 'return', 'throw'].includes(prev.text) || prev.kind === 'op'));
      if (!isUnary) map.set(x, i);
    }
  }
  return map;
}

function findTopLevelText(tokens, start, end, target) {
  let depth = 0;
  for (let i = start; i < end; i++) {
    const x = tokens[i].text;
    if (x === '(' || x === '[' || x === '{') depth++;
    else if (x === ')' || x === ']' || x === '}') depth = Math.max(0, depth - 1);
    else if (depth === 0 && x === target) return i;
  }
  return -1;
}

// 处理后缀链：obj.field / obj.method(...) / arr[i] / obj?.field / fn(...) / T{...}
function inferPostfix(model, start, end, depthGuard) {
  const tokens = model.tokens;
  // 先快速识别整段是否以某个二元运算符/逗号结束 → 这可能是初始化列表或调用参数，找第一个主表达式
  // 对表达式列表（逗号分隔）取第一个（通常用于类型推断的场景，如初始化器首元素）
  const comma = findTopLevelText(tokens, start, end, ',');
  if (comma > 0) {
    // 可能是 map 字面量条目中的 `k, v`，或调用参数列表（不会出现在独立表达式里）
    // 对于初始化列表 `{...}`，这里不是；保守起见取第一个值
    return inferPostfix(model, start, comma, depthGuard);
  }

  // 从左向右解析主表达式与后缀
  let i = start;
  let result = null; // {type}
  let lastMember = null;

  // 主表达式
  const prim = parsePrimaryType(model, i, end, depthGuard);
  if (prim) {
    result = { type: prim.type };
    i = prim.next;
  } else {
    return null;
  }

  while (i < end) {
    const x = tokens[i].text;
    if (x === '.' || x === '?.' || x === '->') {
      let optional = x === '?.';
      const ptr = x === '->';
      let accessor = x;
      // 泛型方法调用： .map<i32>(...) / .is<i32>()
      let nameIdx = i + 1;
      if (nameIdx >= end) break;
      const nameTok = tokens[nameIdx];
      if (nameTok.kind !== 'ident' && nameTok.kind !== 'keyword') { return null; }
      const memberName = nameTok.text;
      let next = nameIdx + 1;
      let typeArgs = null;
      if (tokens[next] && tokens[next].text === '<') {
        const closeAng = matchAngle(tokens, next, end);
        if (closeAng > 0) {
          const raw = model.text.slice(tokens[next].start, tokens[closeAng - 1].end);
          typeArgs = raw.slice(1, -1).trim();
          next = closeAng;
        }
      }
      let memberResult = resolveMemberType(model, result.type, memberName, { pointer: ptr, typeArgs, optional });
      if (memberResult && tokens[next] && tokens[next].text === '(') {
        // 方法调用
        const closeCall = findClosingFromOpen(model, next);
        if (closeCall > 0 && closeCall < end) {
          const callType = memberResult.callReturnType != null ? memberResult.callReturnType : memberCallReturn(result.type, memberName, typeArgs, memberResult, model, next, closeCall);
          result = { type: maybeOptional(callType, optional) };
          lastMember = { name: memberName, call: true, resultType: callType };
          i = closeCall + 1;
          continue;
        }
      }
      if (memberResult) {
        result = { type: maybeOptional(memberResult.type, optional) };
        lastMember = { name: memberName, call: false };
        i = next;
        continue;
      }
      return null;
    }
    if (x === '(') {
      // 调用：结果类型由当前位置的 result 提供（函数类型）
      const close = findClosingFromOpen(model, i);
      if (close < 0 || close >= end) return result;
      // 若是复合类型（如 map）则已在上方处理；这里处理函数类型变量 / 类型构造
      if (result && result.type) {
        // 类型构造 T(...)：T 本身就是类型名
        // 函数类型 `(T) -> U`
        const p = typeUtils.parseTypeString(result.type);
        if (p.base && p.args.length === 0 && isKnownTypeName(model, p.base)) {
          // 类型构造，保持类型
        } else if (isFunctionType(result.type)) {
          const fn = parseFunctionType(result.type);
          result = { type: fn.result || 'unknown' };
        }
      }
      i = close + 1;
      continue;
    }
    if (x === '[') {
      const close = findClosingFromOpen(model, i);
      if (close < 0) break;
      const p = typeUtils.parseTypeString(result.type);
      if (p.pointer) {
        result = { type: typeUtils.buildTypeString(p.base, p.args, { optional: p.optional }) };
      } else {
        const elem = indexedType(model, result.type, tokens, start, i);
        result = { type: elem };
      }
      i = close + 1;
      continue;
    }
    if (x === '{') {
      // 类型构造 `T{...}` 或初始化列表：保持类型
      const close = findClosingFromOpen(model, i);
      if (close < 0) break;
      i = close + 1;
      continue;
    }
    break;
  }
  return result;
}

function maybeOptional(type, optional) {
  if (!optional) return type;
  if (!type) return 'unknown';
  if (typeUtils.isOptionalLike(type)) return type;
  const primitive = ['void', 'bool', 'i8', 'i16', 'i32', 'i64', 'i128', 'u8', 'u16', 'u32', 'u64', 'u128', 'byte', 'char', 'f64'].includes(type);
  if (primitive) return `optional<${type}>`;
  return type;
}

function matchAngle(tokens, i, end) {
  if (tokens[i].text !== '<') return -1;
  let depth = 0;
  for (let k = i; k < end; k++) {
    const x = tokens[k].text;
    if (x === '<') depth++;
    else if (x === '>') {
      depth--;
      if (depth === 0) return k + 1;
    } else if (x === ';' || x === '{' || x === '}') {
      return -1;
    }
  }
  return -1;
}

function isFunctionType(type) {
  return /->/.test(type) && type.trim().startsWith('(');
}
function parseFunctionType(type) {
  const s = type.trim();
  const idx = s.indexOf('->');
  if (idx < 0) return { params: [], result: 'unknown' };
  return { params: s.slice(0, idx).trim(), result: s.slice(idx + 2).trim() };
}

function isKnownTypeName(model, name) {
  if (builtins.TYPE_MAP.has(name)) return true;
  if (model.types.has(name)) return true;
  // 已导入模块导出的类型
  for (const [, target] of model.namespaces || []) {
    if (target.exports.has(name)) return true;
  }
  return false;
}

// 解析主表达式（不含后缀）
function parsePrimaryType(model, i, end, depthGuard) {
  const tokens = model.tokens;
  const t = tokens[i];
  if (!t) return null;

  // 括号表达式
  if (t.text === '(') {
    const close = findClosingFromOpen(model, i);
    if (close < 0 || close >= end) return null;
    const inner = inferExpr(model, i + 1, close, depthGuard + 1);
    return inner ? { type: inner.type, next: close + 1 } : null;
  }
  // 数字字面量
  if (t.kind === 'number') {
    let type = 'i32';
    const raw = t.text;
    const m = raw.match(/(i8|i16|i32|i64|i128|u8|u16|u32|u64|u128|f64|u|i)$/);
    if (m) {
      if (m[1] === 'u') type = 'u32';
      else if (m[1] === 'i') type = 'i32';
      else type = m[1];
    } else if (raw.includes('.') || /[eE]/.test(raw)) type = 'f64';
    return { type, next: i + 1 };
  }
  if (t.kind === 'string') return { type: 'string', next: i + 1 };
  if (t.kind === 'char') return { type: 'char', next: i + 1 };
  if (t.kind === 'template') {
    // 模板字符串可能跨多个 template token（因为插值被拆开）
    let j = i + 1;
    while (j < end && tokens[j].kind === 'template') j++;
    return { type: 'string', next: j };
  }
  if (t.text === 'true' || t.text === 'false') return { type: 'bool', next: i + 1 };
  if (t.text === 'nil') return { type: 'nil', next: i + 1 };

  // 数组/向量/映射等初始化列表字面量：类型名开头
  // 内置类型构造：vector<i32>{...} / vector<i32>(...) / map<string,i32>{...}
  if (t.kind === 'ident' || t.kind === 'keyword' || builtins.TYPE_MAP.has(t.text) || t.text === 'Promise') {
    const word = t.text;
    // this
    if (word === 'this') {
      const scopes = findEnclosingFunctions(model, t.start);
      if (scopes[0]) {
        const selfType = computeThisType(model, scopes[0]);
        return { type: selfType || 'unknown', next: i + 1 };
      }
      return { type: 'unknown', next: i + 1 };
    }
    if (word === 'super') {
      const scopes = findEnclosingFunctions(model, t.start);
      if (scopes[0] && scopes[0].type) {
        const base = scopes[0].type.base;
        const baseName = base ? typeUtils.parseTypeString(base).base : null;
        return { type: baseName || 'unknown', next: i + 1 };
      }
      return { type: 'unknown', next: i + 1 };
    }
    // 先看泛型参数： vector<i32> / Promise<i32>
    let j = i + 1;
    let typeStr = word;
    if (tokens[j] && tokens[j].text === '<') {
      const closeAng = matchAngle(tokens, j, end);
      if (closeAng > 0) {
        const inner = model.text.slice(tokens[j].end, tokens[closeAng - 1].start).trim();
        typeStr = `${word}<${normalizeTypeArgList(inner)}>`;
        j = closeAng;
      }
    }
    // 类型构造 T(...) / T{...} 与函数调用 foo(...)
    if (tokens[j] && (tokens[j].text === '(' || tokens[j].text === '{')) {
      const isTypeConstruct = isKnownTypeName(model, typeUtils.parseTypeString(typeStr).base) || typeUtils.parseTypeString(typeStr).base === 'Promise';
      const sym = resolveIdentifier(model, word, t.start);
      // 若符号是函数/变量，则一定是调用而不是类型构造
      if (isTypeConstruct && !(sym && (sym.kind === 'function' || sym.kind === 'method' || sym.kind === 'variable'))) {
        const close = tokens[j].text === '(' ? findClosingFromOpen(model, j) : findClosingFromOpen(model, j);
        const next = close >= 0 && close < end ? close + 1 : j;
        return { type: typeStr, next };
      }
      // 泛型调用 foo<T>(...)：显式类型实参
      let explicitTypeArgs = null;
      if (j > i + 1 && tokens[j - 1] && tokens[j - 1].text === '>') {
        let lt = -1;
        for (let q = i + 1; q < j; q++) { if (tokens[q].text === '<') { lt = q; break; } }
        if (lt > 0) explicitTypeArgs = model.text.slice(tokens[lt].end, tokens[j - 1].start).trim();
      }
      const close = tokens[j].text === '(' ? findClosingFromOpen(model, j) : findClosingFromOpen(model, j);
      const next = close >= 0 && close < end ? close + 1 : j;
      const fnResult = resolveCallReturnType(model, i, j, null, explicitTypeArgs, sym);
      return { type: fnResult || typeStr || 'unknown', next };
    }
    // 标识符解析
    if (t.kind === 'ident') {
      const sym = resolveIdentifier(model, word, t.start);
      if (sym) {
        // 类型 sym：如果是类/结构体/枚举本身，表示类型构造或静态访问
        if (sym.kind === 'class' || sym.kind === 'struct' || sym.kind === 'interface' || sym.kind === 'enum' || sym.kind === 'alias') {
          if (sym.kind === 'alias' && sym.decl && sym.decl.aliasTarget) {
            return { type: sym.decl.aliasTarget, next: i + 1 };
          }
          return { type: sym.name, next: i + 1 };
        }
        if (sym.kind === 'function' || sym.kind === 'method') {
          // 函数引用
          const sig = sym.signature || '';
          return { type: 'function', next: i + 1 };
        }
        if (sym.kind === 'namespace' && sym.module) {
          return { type: `__namespace__${sym.name}`, next: i + 1 };
        }
        return { type: sym.type || 'unknown', next: i + 1 };
      }
      // 未知标识符：可能是类型名或全局未解析
      if (/^[A-Z]/.test(word)) return { type: word, next: i + 1 };
      return { type: 'unknown', next: i + 1 };
    }
    // 类型关键字本身（如 string）
    if (builtins.TYPE_MAP.has(word)) return { type: word, next: i + 1 };
    return null;
  }
  return null;
}

function normalizeTypeArgList(inner) {
  return typeUtils.splitTopLevel(inner).map((x) => x.replace(/\s+/g, ' ').trim()).join(', ');
}

function memberCallReturn(ownerType, name, typeArgs, memberResult, model, openParenIdx, closeParenIdx) {
  if (memberResult && memberResult.type) return memberResult.type;
  // 内建方法签名已通过 resolveMemberType 返回 returnType
  return 'unknown';
}

// ---------------------------------------------------------------------------
// 符号解析：标识符、模块命名空间、成员
// ---------------------------------------------------------------------------

function getBuiltinTypeMethods(typeStr) {
  const p = typeUtils.parseTypeString(typeStr);
  const base = p.base;
  if (!base) return null;
  // 内建类型方法
  if (builtins.BUILTIN_METHODS[base]) {
    return { kind: 'builtin', base, args: p.args, methods: builtins.BUILTIN_METHODS[base] };
  }
  if (base === 'Promise' && builtins.STATIC_METHODS.Promise) {
    return { kind: 'builtin-static', base, args: p.args, methods: builtins.STATIC_METHODS.Promise };
  }
  return null;
}

function resolveCallReturnType(model, nameIdx, parenIdx, declaredTypeArgs, explicitTypeArgs, passedSym) {
  const tokens = model.tokens;
  const nameTok = tokens[nameIdx];
  if (!nameTok) return null;
  const name = nameTok.text;
  // 类型构造 T(...)（仅当该名称不是函数/变量）
  const p = typeUtils.parseTypeString(name);
  let sym = passedSym !== undefined && passedSym !== null ? passedSym : resolveIdentifier(model, name, nameTok.start);
  if (isKnownTypeName(model, p.base) && !(sym && (sym.kind === 'function' || sym.kind === 'method' || sym.kind === 'variable'))) {
    if (explicitTypeArgs) return `${p.base}<${explicitTypeArgs}>`;
    if (sym && sym.decl && sym.decl.aliasTarget) return sym.decl.aliasTarget;
    return p.base;
  }
  if (sym) {
    if (sym.kind === 'function' || sym.kind === 'method') {
      let ret = sym.returnType || sym.type || 'unknown';
      // 泛型函数：用显式或推断的类型参数替换
      const tps = sym.typeParams || [];
      if (tps.length) {
        let actual = explicitTypeArgs ? typeUtils.splitTopLevel(explicitTypeArgs) : null;
        if (!actual) {
          // 从实参推断
          const close = findClosingFromOpen(model, parenIdx);
          const argStart = parenIdx + 1;
          const args = splitArgs(model, argStart, close);
          actual = [];
          for (let k = 0; k < tps.length; k++) {
            const pidx = (sym.params || []).findIndex((pp) => pp.type === tps[k].name);
            if (pidx >= 0 && args[pidx]) {
              const at = inferTypeRange(model, args[pidx].start, args[pidx].end);
              actual.push(at || tps[k].name);
            } else {
              actual.push(tps[k].name);
            }
          }
        }
        const map = {};
        for (let k = 0; k < tps.length; k++) map[tps[k].name] = actual[k] || tps[k].name;
        ret = typeUtils.substituteType(ret, map);
      }
      return ret;
    }
    if (sym.kind === 'variable') {
      // 变量持有函数类型
      if (sym.type && isFunctionType(sym.type)) {
        return parseFunctionType(sym.type).result;
      }
    }
    if (sym.kind === 'class' || sym.kind === 'struct' || sym.kind === 'interface') {
      return explicitTypeArgs ? `${sym.name}<${explicitTypeArgs}>` : sym.name;
    }
    if (sym.kind === 'enum') return sym.name;
  }
  // 未知函数：按名称猜常见标准库构造
  if (name === 'Error' || name === 'IoError') return name;
  return 'unknown';
}

function resolveIdentifier(model, name, offset) {
  // 1) 局部变量
  const locals = collectLocalVars(model, offset);
  for (const v of locals) {
    if (v.name === name) {
      return {
        name,
        kind: v.kind || 'variable',
        type: v.type || 'unknown',
        detail: v.doc || '',
        documentation: v.doc || '',
        isLocal: true,
        isParam: !!v.param,
        isThis: !!v.isThis,
        param: !!v.param,
        isConst: false,
        range: v.nameRange,
        localsMeta: v,
      };
    }
  }
  // 2) 当前模块可见符号（本地 + import）
  const visible = model.visible || new Map();
  if (visible.has(name)) return visible.get(name);
  // 3) 命名空间别名
  if (model.namespaces && model.namespaces.has(name)) {
    return { name, kind: 'namespace', type: 'namespace', module: model.namespaces.get(name) };
  }
  // 4) 预定义常量
  if (builtins.PREDEFINED_MAP.has(name)) {
    return { name, kind: 'constant', type: name === '__LINE__' || name === '__VERSION__' || name === '__XMCPP__' ? 'i32' : (name === '__DEBUG__' ? 'bool' : 'string'), detail: builtins.PREDEFINED_MAP.get(name).detail, documentation: builtins.PREDEFINED_MAP.get(name).documentation };
  }
  // 5) 内建类型
  if (model.types && model.types.has(name)) {
    const t = model.types.get(name);
    return wsLib.buildTypeSymbol(t, model);
  }
  // 6) 预置输出函数（std.io prelude）
  const bf = builtins.BUILTIN_FUNCTION_MAP.get(name);
  if (bf) {
    return { name, kind: 'function', type: bf.returnType, returnType: bf.returnType, params: bf.params || [], signature: bf.signature, detail: bf.detail, documentation: bf.documentation };
  }
  return null;
}

/**
 * 解析成员的静态类型/调用返回类型。
 * displayType 如 "vector<i32>"、"Console"、"Foo*"
 * 返回 { type, returnType, isCall } 或 null。
 */
function resolveMemberType(model, displayType, memberName, opts) {
  if (!displayType) return null;
  opts = opts || {};
  let p = typeUtils.parseTypeString(displayType);
  // 命名空间占位类型
  if (p.base && p.base.startsWith('__namespace__')) {
    const nsName = p.base.slice('__namespace__'.length);
    const target = model.namespaces && model.namespaces.get(nsName);
    if (target) {
      const sym = target.exports.get(memberName);
      if (sym) return memberToResult(sym, target, p.args);
    }
    return null;
  }
  // 指针 `T*` 或 `->`：解引用
  if (opts.pointer || p.pointer) {
    const inner = typeUtils.buildTypeString(p.base, p.args, { optional: p.optional });
    return resolveMemberType(model, inner, memberName, { ...opts, pointer: false });
  }
  if (displayType === 'unknown' || displayType === 'nil' || !p.base) return null;

  const base = p.base;
  // 内建类型方法
  const builtinMethods = builtins.BUILTIN_METHODS[base];
  if (builtinMethods) {
    const m = builtinMethods.find((x) => x.name === memberName);
    if (m) {
      const map = {};
      if (base === 'vector' && p.args[0]) map.T = p.args[0];
      if (base === 'array' && p.args[0]) map.T = p.args[0];
      if (base === 'map') { if (p.args[0]) map.K = p.args[0]; if (p.args[1]) map.V = p.args[1]; }
      if (base === 'set' && p.args[0]) map.T = p.args[0];
      if (base === 'optional' && p.args[0]) map.T = p.args[0];
      return metaMethodToResult(m, map);
    }
    return null;
  }
  if (base === 'entry') {
    const m = builtins.BUILTIN_METHODS.entry.find((x) => x.name === memberName);
    if (m) {
      const map = {};
      if (p.args[0]) map.K = p.args[0];
      if (p.args[1]) map.V = p.args[1];
      return metaMethodToResult(m, map);
    }
  }
  if (base === 'Promise') {
    // 静态方法（Promise<T>.resolve）
    const st = builtins.STATIC_METHODS.Promise || [];
    const sm = st.find((x) => x.name === memberName);
    if (sm) {
      const map = {};
      if (p.args[0]) map.T = p.args[0];
      return metaMethodToResult(sm, map);
    }
    const inst = builtins.BUILTIN_METHODS.Promise || [];
    const im = inst.find((x) => x.name === memberName);
    if (im) {
      const map = {};
      if (p.args[0]) map.T = p.args[0];
      return metaMethodToResult(im, map);
    }
    return null;
  }
  if (base === 'error') {
    const m = (builtins.BUILTIN_METHODS.error || []).find((x) => x.name === memberName);
    if (m) return metaMethodToResult(m, {});
  }

  // 用户类型（或导入类型）：在模型及已导入模块中查找
  const typeDecl = findTypeDeclaration(model, base);
  if (typeDecl) {
    return resolveTypeMember(model, typeDecl, p, memberName);
  }
  // 内建反射类型（TypeInfo / FieldInfo 等）
  if (builtins.BUILTIN_METHODS[base]) {
    const m = builtins.BUILTIN_METHODS[base].find((x) => x.name === memberName);
    if (m) return metaMethodToResult(m, {});
  }
  // 标准库原始模块中的类型（如 ConsoleFile）
  return null;
}

function metaMethodToResult(meta, map) {
  const ret = meta.returnType ? typeUtils.substituteType(meta.returnType, map) : null;
  return {
    type: ret,
    returnType: ret,
    typeParams: [],
    detail: meta.detail || meta.signature,
    signature: meta.signature,
    documentation: meta.documentation || '',
    isStatic: !!meta.isStatic,
    data: meta,
    params: (meta.params || []).map((pp) => ({ ...pp, type: typeUtils.substituteType(pp.type, map) })),
  };
}

function findTypeDeclaration(model, base) {
  if (model.baseTypeCache && model.baseTypeCache.has(base)) return model.baseTypeCache.get(base);
  let found = null;
  if (model.types && model.types.has(base)) found = model.types.get(base);
  if (!found) {
    // 本地 model 的 imports（文件模块）
    const visible = model.visible || new Map();
    const sym = visible.get(base);
    if (sym && sym.decl && (sym.kind === 'class' || sym.kind === 'struct' || sym.kind === 'interface' || sym.kind === 'enum')) {
      found = sym.decl;
    }
  }
  if (!found && (model.importBindings || model.imports)) {
    for (const b of (model.importBindings || model.imports)) {
      if (b.module && b.module.exports) {
        const sym = b.module.exports.get(base);
        if (sym && sym.decl && (sym.kind === 'class' || sym.kind === 'struct' || sym.kind === 'interface' || sym.kind === 'enum')) {
          found = sym.decl;
          break;
        }
      }
    }
  }
  if (!found && model.index) {
    const t = model.index.types && model.index.types.get(base);
    if (t) found = t;
  }
  if (!model.baseTypeCache) model.baseTypeCache = new Map();
  model.baseTypeCache.set(base, found);
  return found;
}

function resolveTypeMember(model, typeDecl, parsedType, memberName) {
  const genericMap = {};
  const tps = typeDecl.typeParams || [];
  for (let i = 0; i < tps.length; i++) {
    if (parsedType.args[i]) genericMap[tps[i].name] = parsedType.args[i];
  }
  // 字段
  for (const f of typeDecl.fields || []) {
    if (f.name === memberName) {
      return {
        type: typeUtils.substituteType(f.type, genericMap),
        field: f,
        documentation: f.doc || '',
        detail: `${typeUtils.substituteType(f.type, genericMap)} ${f.name}`,
      };
    }
  }
  // 枚举成员：Enum.Member
  if (typeDecl.kind === 'enum') {
    for (const m of typeDecl.enumMembers || []) {
      if (m.name === memberName) {
        return {
          type: typeDecl.name,
          enumMember: m,
          isStatic: true,
          documentation: m.doc || `枚举成员 \`${typeDecl.name}.${m.name}\`${m.valueText != null ? ' = ' + m.valueText : ''}`,
          detail: `${typeDecl.name}.${m.name}${m.valueText != null ? ' = ' + m.valueText : ''}`,
        };
      }
    }
  }
  // 方法
  for (const m of typeDecl.methods || []) {
    if (m.name === memberName) {
      const ret = typeUtils.substituteType(wsLib.effectiveReturn(m), genericMap);
      const params = (m.params || []).map((p) => ({ ...p, type: typeUtils.substituteType(p.type, genericMap) }));
      return {
        type: ret,
        returnType: ret,
        params,
        typeParams: m.typeParams || [],
        signature: buildSubstitutedSignature(m, ret, params, genericMap),
        detail: buildSubstitutedSignature(m, ret, params, genericMap),
        documentation: m.doc || '',
        isMethod: true,
        isStatic: !!m.static,
        field: null,
        decl: m,
        genericMap,
        owner: typeDecl,
      };
    }
  }
  // 继承的基类成员
  if (typeDecl.base) {
    const baseName = typeUtils.parseTypeString(typeDecl.base).base;
    const baseDecl = findTypeDeclaration(model, baseName);
    if (baseDecl) {
      const r = resolveTypeMember(model, baseDecl, typeUtils.parseTypeString(typeDecl.base), memberName);
      if (r) return r;
    }
    // 内建 error 等
    const bm = (builtins.BUILTIN_METHODS[baseName] || []).find((x) => x.name === memberName);
    if (bm) return metaMethodToResult(bm, {});
  }
  // 接口/基类：interface 方法已包含在 methods 中
  return null;
}

function buildSubstitutedSignature(m, ret, params, genericMap) {
  const bits = [];
  if (m.static) bits.push('static');
  if (m.async) bits.push('async');
  const prefix = bits.length ? bits.join(' ') + ' ' : '';
  const pstr = (params || []).map((p) => {
    if (p.variadic) return `...${p.name || 'args'}`;
    return `${p.type || 'unknown'} ${p.name || ''}`.trim();
  }).join(', ');
  let name = m.name;
  if (m.typeParams && m.typeParams.length) name += `<${m.typeParams.map((x) => x.name).join(', ')}>`;
  return `${prefix}${ret} ${name}(${pstr})`;
}

function memberToResult(sym, module, typeArgs) {
  if (!sym) return null;
  if (sym.kind === 'module' || sym.kind === 'namespace') {
    return { type: sym.type || `__namespace__${sym.name}`, isType: true, documentation: sym.documentation || '', detail: sym.detail || '' };
  }
  if (sym.kind === 'class' || sym.kind === 'struct' || sym.kind === 'interface' || sym.kind === 'enum') {
    return { type: typeArgs && typeArgs.length ? `${sym.name}<${typeArgs.join(', ')}>` : sym.name, isType: true };
  }
  if (sym.kind === 'function' || sym.kind === 'method') {
    let ret = sym.returnType || sym.type || 'unknown';
    if (sym.typeParams && sym.typeParams.length && typeArgs && typeArgs.length) {
      const map = {};
      sym.typeParams.forEach((tp, i) => { map[tp.name] = typeArgs[i] || tp.name; });
      ret = typeUtils.substituteType(ret, map);
    }
    return { type: ret, returnType: ret, sym, documentation: sym.documentation, detail: sym.detail, signature: sym.signature };
  }
  return { type: sym.type || 'unknown', sym, documentation: sym.documentation, detail: sym.detail };
}

function indexedType(model, baseType, tokens, start, bracketIdx) {
  const p = typeUtils.parseTypeString(baseType);
  if (p.base === 'vector' || p.base === 'array') return p.args[0] || 'unknown';
  if (p.base === 'map') return p.args[1] || 'unknown';
  if (p.base === 'string') return 'char';
  if (p.base && p.base.startsWith('__namespace__')) return 'unknown';
  // 用户类型 operator[]
  const decl = findTypeDeclaration(model, p.base);
  if (decl) {
    const op = (decl.methods || []).find((m) => m.operator === '[]');
    if (op) return typeUtils.substituteType(op.returnType, typeMapOf(decl, p));
  }
  return 'unknown';
}

function typeMapOf(decl, parsedType) {
  const map = {};
  (decl.typeParams || []).forEach((tp, i) => { map[tp.name] = parsedType.args[i] || tp.name; });
  return map;
}

// 解构：从 initType 推断 [a, b, ...] 分量类型
function destructureTypes(initType, count) {
  const out = [];
  if (!initType) return out;
  const p = typeUtils.parseTypeString(initType);
  if (p.base === 'vector' || p.base === 'array') {
    for (let i = 0; i < count; i++) out.push(p.args[0] || 'unknown');
    return out;
  }
  if (p.base.startsWith('[') && p.base.endsWith(']')) {
    const elems = typeUtils.splitTopLevel(p.base.slice(1, -1));
    for (let i = 0; i < count; i++) out.push(elems[i] || 'unknown');
    return out;
  }
  return out;
}

// 集合元素类型（for 循环）
function elementTypeOf(iterType) {
  if (!iterType) return null;
  const p = typeUtils.parseTypeString(iterType);
  if (p.base === 'vector' || p.base === 'array' || p.base === 'set') return p.args[0] || 'unknown';
  if (p.base === 'string') return 'char';
  if (p.base === 'map') {
    const k = p.args[0] || 'unknown';
    const v = p.args[1] || 'unknown';
    return `entry<${k}, ${v}>`;
  }
  if (p.base === 'range') return 'i32';
  // 枚举迭代
  return null;
}

// 拆分调用实参（顶层逗号）
function splitArgs(model, start, end) {
  const tokens = model.tokens;
  const out = [];
  if (start == null || end == null || start >= end) return out;
  let depth = 0;
  let curStart = start;
  for (let i = start; i < end; i++) {
    const x = tokens[i].text;
    if (x === '(' || x === '[' || x === '{' || x === '<') depth++;
    else if (x === ')' || x === ']' || x === '}' || x === '>') depth = Math.max(0, depth - 1);
    else if (x === ',' && depth === 0) {
      out.push({ start: curStart, end: i });
      curStart = i + 1;
    }
  }
  if (curStart < end) out.push({ start: curStart, end });
  return out;
}

// ---------------------------------------------------------------------------
// 成员补全条目：把类型的方法/字段转成统一的 Completion 描述
// ---------------------------------------------------------------------------

/**
 * 列出某类型（displayType，如 vector<i32>）的所有成员。
 * 返回 [{ name, kind, detail, documentation, insertText?, params, returnType, ... }]
 */
function listTypeMembers(model, displayType) {
  const out = [];
  if (!displayType) return out;
  const p = typeUtils.parseTypeString(displayType);
  if (!p.base) return out;

  // 命名空间：模块导出符号
  if (p.base.startsWith('__namespace__')) {
    const nsName = p.base.slice('__namespace__'.length);
    let target = model.namespaces && model.namespaces.get(nsName);
    if (!target && model.index && model.index.modules) target = model.index.modules.get(nsName);
    if (target) {
      for (const [name, sym] of target.exports) {
        out.push({
          name,
          kind: sym.kind,
          detail: sym.detail || `${sym.type || ''} ${name}`.trim(),
          documentation: sym.documentation || '',
          returnType: sym.type,
          sig: sym,
        });
      }
      // 子命名空间
      if (target.namespaces) {
        for (const [subName, subMod] of target.namespaces) {
          if (!out.some((x) => x.name === subName)) {
            out.push({
              name: subName, kind: 'module',
              detail: `模块 ${subMod.spec || subName}`,
              documentation: (subMod.meta && subMod.meta.documentation) || '',
            });
          }
        }
      }
    }
    return out;
  }

  const genericMap = {};
  if (p.base === 'vector' || p.base === 'array' || p.base === 'set' || p.base === 'optional') {
    if (p.args[0]) genericMap.T = p.args[0];
  }
  if (p.base === 'map') {
    if (p.args[0]) genericMap.K = p.args[0];
    if (p.args[1]) genericMap.V = p.args[1];
  }
  if (p.base === 'Promise' && p.args[0]) genericMap.T = p.args[0];
  if (p.base === 'entry') {
    if (p.args[0]) genericMap.K = p.args[0];
    if (p.args[1]) genericMap.V = p.args[1];
  }

  // 内建类型方法
  const builtinList = builtins.BUILTIN_METHODS[p.base];
  if (builtinList) {
    for (const m of builtinList) {
      const ret = typeUtils.substituteType(m.returnType, genericMap);
      const params = (m.params || []).map((pp) => ({ ...pp, type: typeUtils.substituteType(pp.type, genericMap) }));
      out.push({
        name: m.name,
        kind: m.kind === K.FIELD ? 'field' : 'method',
        detail: buildMetaSig(m, ret, params),
        documentation: m.documentation || '',
        returnType: ret,
        params,
        meta: m,
        insertParams: true,
      });
    }
  }
  // Promise 静态方法
  if (p.base === 'Promise') {
    for (const m of builtins.STATIC_METHODS.Promise || []) {
      const ret = typeUtils.substituteType(m.returnType, genericMap);
      const params = (m.params || []).map((pp) => ({ ...pp, type: typeUtils.substituteType(pp.type, genericMap) }));
      out.push({
        name: m.name, kind: 'method', detail: buildMetaSig(m, ret, params) + '（静态）',
        documentation: m.documentation || '', returnType: ret, params, meta: m, static: true, insertParams: true,
      });
    }
  }
  if (p.base === 'error') {
    for (const m of builtins.BUILTIN_METHODS.error || []) {
      out.push({ name: m.name, kind: 'method', detail: m.signature, documentation: m.documentation, returnType: m.returnType, params: m.params || [], meta: m, insertParams: true });
    }
  }
  if (p.base === 'entry') {
    for (const f of builtins.BUILTIN_METHODS.entry || []) {
      out.push({ name: f.name, kind: 'field', detail: `${typeUtils.substituteType(f.returnType, genericMap)} ${f.name}`, documentation: f.documentation || '', returnType: typeUtils.substituteType(f.returnType, genericMap) });
    }
  }

  // 用户类型
  const typeDecl = findTypeDeclaration(model, p.base);
  if (typeDecl) {
    const map = typeMapOf(typeDecl, p);
    // 字段
    for (const f of typeDecl.fields || []) {
      const ft = typeUtils.substituteType(f.type, map);
      out.push({
        name: f.name,
        kind: 'field',
        detail: `${ft} ${f.name}${f.tag ? ' ' + f.tag : ''}`,
        documentation: f.doc || '',
        returnType: ft,
        access: f.access,
        static: f.static,
      });
    }
    // 枚举成员
    for (const m of typeDecl.enumMembers || []) {
      out.push({
        name: m.name,
        kind: 'enumMember',
        detail: `${typeDecl.name}.${m.name}${m.valueText != null ? ' = ' + m.valueText : ''}`,
        documentation: m.doc || `枚举成员（${typeDecl.name}）`,
        returnType: typeDecl.name,
        enumMember: m,
      });
    }
    // 方法
    for (const m of typeDecl.methods || []) {
      const ret = typeUtils.substituteType(wsLib.effectiveReturn(m), map);
      const params = (m.params || []).map((pp) => ({ ...pp, type: typeUtils.substituteType(pp.type, map) }));
      out.push({
        name: m.name,
        kind: m.operator ? 'operator' : 'method',
        detail: buildSubstitutedSignature(m, ret, params, map),
        documentation: m.doc || '',
        returnType: ret,
        params,
        decl: m,
        access: m.access,
        static: m.static,
        insertParams: true,
      });
    }
    // 继承的基类/接口成员
    for (const iface of typeDecl.interfaces || []) {
      const baseName = typeUtils.parseTypeString(iface).base;
      const baseDecl = findTypeDeclaration(model, baseName);
      if (baseDecl) mergeTypeMembers(out, baseDecl, typeUtils.parseTypeString(iface), model);
    }
    if (typeDecl.base) {
      const baseName = typeUtils.parseTypeString(typeDecl.base).base;
      const baseDecl = findTypeDeclaration(model, baseName);
      if (baseDecl) mergeTypeMembers(out, baseDecl, typeUtils.parseTypeString(typeDecl.base), model);
      else {
        const bl = builtins.BUILTIN_METHODS[baseName];
        if (bl) for (const m of bl) out.push({ name: m.name, kind: 'method', detail: m.signature, documentation: m.documentation, returnType: m.returnType, params: m.params || [] });
      }
    }
  }
  // 内建反射等类型
  if (!typeDecl && builtins.BUILTIN_METHODS[p.base]) {
    // already handled
  }
  // 去掉重名（保留先出现的）
  const seen = new Set();
  return out.filter((x) => {
    if (seen.has(x.name)) return false;
    seen.add(x.name);
    return true;
  });
}

function mergeTypeMembers(out, baseDecl, parsedBase, model) {
  const map = typeMapOf(baseDecl, parsedBase);
  for (const m of baseDecl.methods || []) {
    const ret = typeUtils.substituteType(wsLib.effectiveReturn(m), map);
    const params = (m.params || []).map((pp) => ({ ...pp, type: typeUtils.substituteType(pp.type, map) }));
    out.push({
      name: m.name, kind: 'method', detail: buildSubstitutedSignature(m, ret, params, map),
      documentation: m.doc || '', returnType: ret, params, decl: m, access: m.access, static: m.static, insertParams: true,
    });
  }
  for (const f of baseDecl.fields || []) {
    const ft = typeUtils.substituteType(f.type, map);
    out.push({ name: f.name, kind: 'field', detail: `${ft} ${f.name}`, documentation: f.doc || '', returnType: ft, access: f.access });
  }
}

function buildMetaSig(m, ret, params) {
  const pstr = (params || []).map((pp) => {
    if (pp.variadic) return `...${pp.name || 'args'}`;
    const t = pp.type || 'unknown';
    let s = `${t} ${pp.name || ''}`.trim();
    if (pp.defaultText != null) s += ` = ${pp.defaultText}`;
    return s;
  }).join(', ');
  let prefix = '';
  if (m.isStatic || /^static\s/.test(m.signature || '')) prefix = 'static ';
  const name = m.name;
  return `${prefix}${ret} ${name}(${pstr})`;
}

/**
 * 解析 offset 处 `.` / `->` / `?.` / `::` 之前的接收者类型。
 * 返回 { type, text } 或 null。
 */
function receiverTypeBeforeDot(model, dotIdx) {
  if (dotIdx <= 0) return null;
  const tokens = model.tokens;
  // 注意：findExprStartBefore 接受的是“点号 token 索引”，用 dotIdx 本身（end = 点号位置）
  const start = tokenIndexOfRecevierStart(model, dotIdx);
  if (start < 0 || start >= dotIdx) return null;
  const type = inferTypeRange(model, start, dotIdx);
  return type ? { type, start, end: dotIdx } : null;
}

// 从点号（含）向左回溯，取点号左侧表达式的起点 token 索引
function tokenIndexOfRecevierStart(model, dotIdx) {
  const tokens = model.tokens;
  if (dotIdx <= 0) return -1;
  return findExprStartBefore(model, dotIdx);
}

// 从 end-1（点号左侧）向左回溯，确定接收者表达式起点。
// 识别标识符链、成员访问链、调用/索引结果与泛型实参，遇到运算符或语句边界即停止。
function findExprStartBefore(model, end) {
  const tokens = model.tokens;
  if (end <= 0) return -1;
  let i = end - 1;
  let start = i;
  let guard = 0;
  const baseLine = tokens[start] ? tokens[start].line : 0;
  while (i >= 0 && guard++ < 500) {
    const tk = tokens[i];
    const x = tk.text;
    // 不跨行回溯普通标识符/点号链（未完成的上一行语句不应并入当前接收者）
    if (tk.line !== baseLine) break;

    // 跳过闭合括号，转到对应开括号
    if (x === ')' || x === ']') {
      const open = findOpenForClose(model, i);
      if (open < 0) break;
      start = open;
      i = open - 1;
      // 开括号可能属于调用/索引链，其前方可能是函数名或成员
      continue;
    }
    // 泛型实参 `foo<T>` 或调用结果：向左跨过 <...>
    if (x === '>') {
      let depth = 0;
      let k = i;
      while (k >= 0) {
        if (tokens[k].text === '>') depth++;
        else if (tokens[k].text === '<') {
          depth--;
          if (depth === 0) break;
        }
        k--;
      }
      if (k < 0) break;
      start = k;
      i = k - 1;
      continue;
    }
    // 标识符/关键字/字面量
    if (tk.kind === 'ident' || tk.kind === 'keyword' || tk.kind === 'number' || tk.kind === 'string' || tk.kind === 'char' || tk.kind === 'template') {
      if (isStatementKeyword(x) && x !== 'this' && x !== 'super') break;
      start = i;
      i--;
      // 成员访问符：点号连接的链继续
      if (i >= 0 && (tokens[i].text === '.' || tokens[i].text === '?.' || tokens[i].text === '->')) {
        i--;
        continue;
      }
      // 一元/取地址/解引用前缀
      if (i >= 0 && (tokens[i].text === '&' || tokens[i].text === '*' || tokens[i].text === '!')) {
        start = i;
        i--;
      }
      break;
    }
    // 类型转换/构造 T{...} 作为接收者：罕见，遇到花括号直接停
    break;
  }
  return start;
}

function isStatementKeyword(x) {
  return ['return', 'if', 'else', 'while', 'for', 'switch', 'case', 'throw', 'defer', 'yield', 'out', 'break', 'continue', 'catch', 'await', 'in', 'auto', 'const', 'static', 'export', 'import', 'where', 'public', 'private', 'protected', 'new'].includes(x);
}

// 收集函数调用上下文（用于 SignatureHelp）
function findCallContext(model, offset) {
  const tokens = model.tokens;
  const last = tokenIndexBeforeOffset(model, offset);
  // 向上找最近的未闭合 '(', 且它前面是 callee
  let stack = [];
  for (let i = 0; i <= last; i++) {
    const x = tokens[i].text;
    if (x === '(') stack.push(i);
    else if (x === ')') stack.pop();
  }
  if (!stack.length) return null;
  // 取最内层且该 ( 前面是标识符/成员访问的调用
  for (let k = stack.length - 1; k >= 0; k--) {
    const openIdx = stack[k];
    const prev = tokens[openIdx - 1];
    if (!prev) continue;
    if (!(prev.kind === 'ident' || prev.kind === 'keyword' || prev.text === '>' || prev.text === ')' || prev.text === ']')) continue;
    // 统计当前是第几个实参
    let argIndex = 0;
    let depth = 0;
    for (let i = openIdx + 1; i <= last; i++) {
      const x = tokens[i].text;
      if (x === '(' || x === '[' || x === '{') depth++;
      else if (x === ')' || x === ']' || x === '}') depth = Math.max(0, depth - 1);
      else if (x === ',' && depth === 0) argIndex++;
    }
    // 判断 callee 是否为成员调用
    let dotIdx = -1;
    if (prev.text === '>' || prev.text === ')' || prev.text === ']') {
      // 泛型调用 foo<T>( 或函数调用结果；找匹配的 <
      if (prev.text === '>') {
        let d = 0;
        let p = openIdx - 1;
        while (p >= 0) {
          if (tokens[p].text === '>') d++;
          else if (tokens[p].text === '<') { d--; if (d === 0) break; }
          p--;
        }
        if (p > 0 && tokens[p - 1] && tokens[p - 1].kind === 'ident') {
          dotIdx = p - 1;
        }
      }
    } else {
      dotIdx = openIdx - 1;
    }
    return { openIdx, calleeIdx: dotIdx, argIndex, stack };
  }
  return null;
}

module.exports = {
  // 作用域 & 符号
  collectLocalVars,
  findEnclosingFunctions,
  enclosingStatementBlocks,
  resolveIdentifier,
  findTypeDeclaration,
  // 类型推断
  inferTypeRange,
  receiverTypeBeforeDot,
  listTypeMembers,
  resolveMemberType,
  elementTypeOf,
  destructureTypes,
  splitArgs,
  // 调用上下文
  findCallContext,
  // utilities
  findClosingFromOpen,
  findOpenForClose,
  tokenIndexBeforeOffset,
};

/**
 * 收集 offset 处所有“可补全的全局/局部符号”：
 * 局部变量/参数 → 当前模块可见符号（本地 + import）→ 命名空间别名 → 预定义常量 → 内建类型/函数。
 * 返回统一格式 [{ name, kind, detail, documentation, type }]。
 */
function visibleSymbolsAt(model, offset) {
  const out = [];
  const seen = new Set();
  const add = (sym) => {
    if (!sym || !sym.name || seen.has(sym.name)) return;
    seen.add(sym.name);
    out.push(sym);
  };

  // 1. 局部变量（最内层优先，后声明覆盖先声明由 collectLocalVars 保证）
  const locals = collectLocalVars(model, offset);
  for (const v of locals) {
    add({
      name: v.name,
      kind: v.param ? 'variable' : (v.kind || 'variable'),
      type: v.type || 'unknown',
      detail: v.param ? `参数 ${v.type || 'unknown'} ${v.name}` : `${v.type || 'unknown'} ${v.name}`,
      documentation: v.doc || '',
      isLocal: true,
      param: !!v.param,
      isThis: !!v.isThis,
    });
  }

  // 2. 当前模块可见符号（import 的导出 + export list 等）
  if (model.visible) {
    for (const [name, sym] of model.visible) {
      if (!sym) continue;
      add({
        name,
        kind: sym.kind,
        type: sym.type,
        detail: sym.detail || `${sym.type || ''} ${name}`.trim(),
        documentation: sym.documentation || '',
        returnType: sym.returnType,
        params: sym.params,
        sig: sym,
      });
    }
  }

  // 3. 本地顶层符号（module.localSymbols 在 workspace.buildFileModule 中建立）
  if (model.localSymbols) {
    for (const [name, sym] of model.localSymbols) {
      if (!sym) continue;
      add({
        name,
        kind: sym.kind,
        type: sym.type,
        detail: sym.detail || `${sym.type || ''} ${name}`.trim(),
        documentation: sym.documentation || '',
        returnType: sym.returnType,
        params: sym.params,
        sig: sym,
      });
    }
  }

  // 4. 命名空间别名
  if (model.namespaces) {
    for (const [alias, mod] of model.namespaces) {
      add({
        name: alias,
        kind: 'module',
        type: 'namespace',
        detail: `模块 ${mod.spec || mod.name || ''}`.trim(),
        documentation: mod.meta ? mod.meta.documentation || mod.meta.detail || '' : `命名空间别名 → ${mod.name || mod.spec || ''}`,
      });
    }
  }

  // 5. 预定义常量 / 内建函数 / 内建类型
  for (const c of builtins.PREDEFINED_CONSTANTS) {
    add({ name: c.label, kind: 'constant', type: c.label === '__LINE__' || c.label === '__VERSION__' || c.label === '__XMCPP__' ? 'i32' : (c.label === '__DEBUG__' ? 'bool' : 'string'), detail: c.detail, documentation: c.documentation });
  }
  for (const f of builtins.BUILTIN_FUNCTIONS) {
    add({
      name: f.name, kind: 'function', type: f.returnType, returnType: f.returnType,
      detail: f.signature, documentation: f.documentation, params: f.params || [], signature: f.signature,
      prelude: !!f.prelude, builtin: !!f.builtin,
    });
  }
  for (const t of builtins.TYPE_ITEMS) {
    add({ name: t.label, kind: 'type', type: t.label, detail: t.detail, documentation: t.documentation, insertText: t.snippet ? null : undefined, typeItem: t });
  }
  for (const c of builtins.CONSTRAINTS) {
    add({ name: c.label, kind: 'constraint', type: 'constraint', detail: c.detail, documentation: c.documentation });
  }

  return out;
}

module.exports.visibleSymbolsAt = visibleSymbolsAt;
