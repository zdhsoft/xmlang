// 轻量源码结构解析器：解析 xmcpp 文件里的 import、顶层声明（函数/类/结构体/接口/枚举/类型别名/全局变量）
// 以及类/结构体成员。仅需支持补全、悬停和签名提示，不追求与编译器前端完全一致。
'use strict';

const { tokenize, TYPE_KEYWORDS } = require('./lexer');

// 计算 () [] {} 的配对关系
function computeMatches(tokens) {
  const matchOpen = new Array(tokens.length).fill(-1);
  const matchClose = new Array(tokens.length).fill(-1);
  const stacks = { '(': [], '[': [], '{': [] };
  const closes = { ')': '(', ']': '[', '}': '{' };
  for (let i = 0; i < tokens.length; i++) {
    const t = tokens[i].text;
    if (t === '(' || t === '[' || t === '{') {
      stacks[t].push(i);
    } else if (t === ')' || t === ']' || t === '}') {
      const open = closes[t];
      const st = stacks[open];
      if (st.length) {
        const oi = st.pop();
        matchOpen[i] = oi;
        matchClose[oi] = i;
      }
    }
  }
  return { matchOpen, matchClose };
}

// 从开括号 i 跳到闭括号之后；不可匹配时返回 tokens.length
function skipBalanced(tokens, i, open, close) {
  if (i < 0 || i >= tokens.length || tokens[i].text !== open) return i;
  let depth = 0;
  for (; i < tokens.length; i++) {
    if (tokens[i].text === open) depth++;
    else if (tokens[i].text === close) {
      depth--;
      if (depth === 0) return i + 1;
    }
  }
  return tokens.length;
}

// 向上收集声明前的文档注释（// 或 /** */）
function docCommentBefore(text, line) {
  if (!line || line <= 1) return '';
  const lines = text.split('\n');
  let idx = line - 2;
  const out = [];
  while (idx >= 0) {
    const tr = lines[idx].trim();
    if (tr.startsWith('//')) {
      out.unshift(tr.replace(/^\/\/\/?\s?/, ''));
      idx--;
      continue;
    }
    if (tr === '') break;
    if (tr.endsWith('*/')) {
      const block = [];
      let k = idx;
      while (k >= 0 && !lines[k].includes('/*')) {
        block.unshift(lines[k].trim());
        k--;
      }
      if (k >= 0) {
        const seg = lines[k].slice(lines[k].indexOf('/*') + 2).replace(/\*\/\s*$/, '').trim();
        if (seg) block.unshift(seg);
      }
      const cleaned = block
        .map((s) => s.replace(/^\*\s?/, ''))
        .filter((s) => s.length > 0)
        .join('\n');
      if (cleaned) out.unshift(cleaned);
      break;
    }
    break;
  }
  return out.join('\n').trim();
}

/**
 * 解析类型引用。返回 { type: string, next: index } 或 null。
 * 支持：基础类型、限定名 Foo.Bar、泛型 vector<i32>/map<string, i32>/array<i32, 4>、
 *       元组 [T1, T2]、函数类型 (T) -> U、后缀 * 与 ?。
 */
function parseTypeRef(tokens, i, end) {
  const n = end == null ? tokens.length : end;
  if (i >= n) return null;
  const t = tokens[i];

  // 元组 [T1, T2]
  if (t.text === '[') {
    let j = i + 1;
    const args = [];
    while (j < n && tokens[j].text !== ']') {
      const r = parseTypeRef(tokens, j, n);
      if (!r) break;
      args.push(r.type);
      j = r.next;
      if (j < n && tokens[j].text === ',') { j++; continue; }
      break;
    }
    if (j < n && tokens[j].text === ']') j++;
    return finishTypeSuffix(tokens, j, n, `[${args.join(', ')}]`);
  }

  // 括号 / 函数类型 (T1, T2) -> U
  if (t.text === '(') {
    let j = i + 1;
    const args = [];
    while (j < n && tokens[j].text !== ')') {
      const r = parseTypeRef(tokens, j, n);
      if (!r) break;
      args.push(r.type);
      j = r.next;
      if (j < n && tokens[j].text === ',') { j++; continue; }
      break;
    }
    if (j < n && tokens[j].text === ')') j++;
    if (j < n && tokens[j].text === '->') {
      const r = parseTypeRef(tokens, j + 1, n);
      const result = r ? r.type : 'unknown';
      return finishTypeSuffix(tokens, r ? r.next : j + 1, n, `(${args.join(', ')}) -> ${result}`);
    }
    if (args.length === 1) return finishTypeSuffix(tokens, j, n, args[0]);
    return finishTypeSuffix(tokens, j, n, `(${args.join(', ')})`);
  }

  if (!(t.kind === 'ident' || TYPE_KEYWORDS.has(t.text) || t.kind === 'keyword' && t.text === 'Promise')) {
    return null;
  }

  let name = t.text;
  let j = i + 1;
  // 限定名 a.b::c（必须同一行且紧邻，避免把未完成的 `obj.` 行当成类型名吞掉后续声明）
  while (j + 1 < n && (tokens[j].text === '.' || tokens[j].text === '::')) {
    const sep = tokens[j];
    const nx = tokens[j + 1];
    if (sep.line !== nx.line || sep.start !== tokens[j - 1].end || nx.start !== sep.end) break;
    if (nx.kind === 'ident' || TYPE_KEYWORDS.has(nx.text) || nx.kind === 'keyword') {
      name += sep.text + nx.text;
      j += 2;
      continue;
    }
    break;
  }

  // 泛型参数
  if (j < n && tokens[j].text === '<') {
    let k = j + 1;
    const args = [];
    let ok = false;
    while (k < n) {
      if (tokens[k].text === '>') { ok = true; break; }
      let argType = null;
      if (tokens[k].kind === 'number') {
        argType = tokens[k].text;
        k++;
      } else {
        const r = parseTypeRef(tokens, k, n);
        if (!r) { ok = false; break; }
        argType = r.type;
        k = r.next;
      }
      args.push(argType);
      if (k < n && tokens[k].text === ',') { k++; continue; }
      if (k < n && tokens[k].text === '>') { ok = true; break; }
      // 解析失败
      ok = false;
      break;
    }
    if (ok && k < n && tokens[k].text === '>') {
      name = `${name}<${args.join(', ')}>`;
      j = k + 1;
    }
  }

  return finishTypeSuffix(tokens, j, n, name);
}

function finishTypeSuffix(tokens, j, n, type) {
  let out = type;
  while (j < n && (tokens[j].text === '*' || tokens[j].text === '?')) {
    out += tokens[j].text;
    j++;
  }
  return { type: out, next: j };
}

// 解析泛型参数列表 <T: Constraint + C2, U>
function parseTypeParams(tokens, i, end) {
  const n = end == null ? tokens.length : end;
  if (i >= n || tokens[i].text !== '<') return null;
  let j = i + 1;
  const params = [];
  while (j < n && tokens[j].text !== '>') {
    if (tokens[j].kind !== 'ident') {
      // 非法，向前恢复到 >
      j++;
      continue;
    }
    const p = { name: tokens[j].text, constraints: [] };
    j++;
    if (j < n && tokens[j].text === ':') {
      j++;
      while (j < n && tokens[j].kind === 'ident') {
        p.constraints.push(tokens[j].text);
        j++;
        if (j < n && tokens[j].text === '+') { j++; continue; }
        break;
      }
    }
    params.push(p);
    if (j < n && tokens[j].text === ',') { j++; continue; }
    break;
  }
  if (j < n && tokens[j].text === '>') j++;
  else return null;
  return { params, next: j };
}

// 解析参数列表 (T a, ...rest, T b = default)
function parseParams(tokens, i, end, text) {
  const n = end == null ? tokens.length : end;
  if (i >= n || tokens[i].text !== '(') return { params: [], next: i };
  let j = i + 1;
  const params = [];
  while (j < n && tokens[j].text !== ')') {
    let variadic = false;
    let name = '';
    let type = 'unknown';
    if (tokens[j].text === '...') {
      variadic = true;
      j++;
      if (j < n && tokens[j].kind === 'ident') { name = tokens[j].text; j++; }
    } else {
      const r = parseTypeRef(tokens, j, n);
      if (!r) {
        j++;
        continue;
      }
      type = r.type;
      j = r.next;
      if (j < n && tokens[j].kind === 'ident') { name = tokens[j].text; j++; }
      else if (j < n && (TYPE_KEYWORDS.has(tokens[j].text))) { name = tokens[j].text; j++; }
    }
    let defaultText;
    if (j < n && tokens[j].text === '=') {
      const startTok = tokens[j + 1] || tokens[j];
      const lastStart = startTok.start;
      j++;
      let depth = 0;
      let lastTok = startTok;
      while (j < n) {
        const x = tokens[j].text;
        if (x === ',' && depth === 0) break;
        if (x === ')' && depth === 0) break;
        if (x === '(' || x === '[' || x === '{' || x === '<') depth++;
        else if (x === ')' || x === ']' || x === '}' || x === '>') depth = Math.max(0, depth - 1);
        lastTok = tokens[j];
        j++;
      }
      if (text && lastTok) defaultText = text.slice(lastStart, lastTok.end).trim();
    }
    params.push({ name, type, variadic, defaultText });
    if (j < n && tokens[j].text === ',') { j++; continue; }
    break;
  }
  if (j < n && tokens[j].text === ')') j++;
  return { params, next: j };
}

// 跳过泛型调用/类型后的 <...>
function skipAngleGroup(tokens, i, end) {
  const n = end == null ? tokens.length : end;
  if (i >= n || tokens[i].text !== '<') return -1;
  let depth = 0;
  for (let j = i; j < n; j++) {
    const x = tokens[j].text;
    if (x === '<') depth++;
    else if (x === '>') {
      depth--;
      if (depth === 0) return j + 1;
    } else if (x === ';' || x === '{' || x === '}' || x === '=') {
      return -1;
    }
  }
  return -1;
}

function parseModulePath(tokens, j, text) {
  const n = tokens.length;
  if (j < n && tokens[j].kind === 'string') {
    const tk = tokens[j];
    return {
      path: tk.text.slice(1, -1),
      start: tk.start,
      end: tk.end,
      specRange: { start: tk.start, end: tk.end },
      next: j + 1,
    };
  }
  const startTok = tokens[j];
  const parts = [];
  let lastTok = null;
  while (j < n) {
    const tk = tokens[j];
    if (tk.kind === 'ident' || tk.kind === 'keyword' || TYPE_KEYWORDS.has(tk.text)) {
      if (tk.text === 'as' || tk.text === 'from' || tk.text === 'import' || tk.text === 'export') break;
      parts.push(tk.text);
      lastTok = tk;
      j++;
      if (j < n && tokens[j].text === '.') {
        parts.push('.');
        lastTok = tokens[j];
        j++;
        continue;
      }
      break;
    }
    break;
  }
  if (!startTok || !lastTok) return { path: '', start: startTok ? startTok.start : 0, end: startTok ? startTok.start : 0, specRange: null, next: j };
  return {
    path: parts.join(''),
    start: startTok.start,
    end: lastTok.end,
    specRange: { start: startTok.start, end: lastTok.end },
    next: j,
  };
}

function parseImportAt(tokens, i, text) {
  const n = tokens.length;
  const startTok = tokens[i];
  let j = i + 1;
  const selective = [];
  let alias = null;
  let selectiveNames = false;
  if (j < n && tokens[j].text === '{') {
    selectiveNames = true;
    j++;
    while (j < n && tokens[j].text !== '}') {
      if (tokens[j].kind === 'ident' || tokens[j].kind === 'keyword') {
        const name = tokens[j].text;
        const nameStart = tokens[j].start;
        const nameEnd = tokens[j].end;
        j++;
        let asName = null;
        if (j < n && tokens[j].text === 'as') {
          j++;
          if (j < n) { asName = tokens[j].text; j++; }
        }
        selective.push({ name, alias: asName, start: nameStart, end: nameEnd });
      } else {
        j++;
      }
      if (j < n && tokens[j].text === ',') j++;
      else if (j < n && tokens[j].text !== '}') {
        // 恢复：遇到 from 或 ; 提前停止
        if (tokens[j].text === 'from' || tokens[j].text === ';') break;
      }
    }
    if (j < n && tokens[j].text === '}') j++;
    if (j < n && tokens[j].text === 'from') j++;
    const pr = parseModulePath(tokens, j, text);
    j = pr.next;
    return {
      import: {
        path: pr.path,
        alias: null,
        selective,
        selectiveNames,
        specRange: pr.specRange,
        line: startTok.line,
        start: startTok.start,
        end: tokens[Math.min(j, n - 1)] ? tokens[Math.min(j, n - 1)].end : startTok.end,
      },
      next: j,
    };
  }
  const pr = parseModulePath(tokens, j, text);
  j = pr.next;
  if (j < n && tokens[j].text === 'as') {
    j++;
    if (j < n && tokens[j].kind === 'ident') { alias = tokens[j].text; j++; }
  }
  return {
    import: {
      path: pr.path,
      alias,
      selective,
      selectiveNames,
      specRange: pr.specRange,
      line: startTok.line,
      start: startTok.start,
      end: pr.end,
    },
    next: j,
  };
}

// 跳过直到分号（含分号），平衡各种括号
function skipStatement(tokens, j, end) {
  const n = end == null ? tokens.length : end;
  let depth = 0;
  while (j < n) {
    const x = tokens[j].text;
    if (x === '{' || x === '(' || x === '[') depth++;
    else if (x === '}' || x === ')' || x === ']') {
      if (depth === 0) return j;
      depth--;
    } else if (x === ';' && depth === 0) {
      return j + 1;
    }
    j++;
  }
  return n;
}

// 跳过表达式直到遇到顶层的 stop 文本之一
function skipUntil(tokens, j, end, stopSet) {
  const n = end == null ? tokens.length : end;
  let depth = 0;
  while (j < n) {
    const x = tokens[j].text;
    if (depth === 0 && stopSet.has(x)) return j;
    if (x === '(' || x === '[' || x === '{') depth++;
    else if (x === ')' || x === ']' || x === '}') {
      if (depth === 0) return j;
      depth--;
    }
    j++;
  }
  return n;
}

// 解析 @decorator(args)
function parseDecoratorAt(tokens, i, text) {
  let j = i + 1;
  let name = '';
  if (j < tokens.length) { name = tokens[j].text; j++; }
  let argsText = '';
  if (j < tokens.length && tokens[j].text === '(') {
    const open = j;
    j = skipBalanced(tokens, j, '(', ')');
    const closeIdx = Math.min(tokens.length - 1, j - 1);
    argsText = text ? text.slice(tokens[open].end, tokens[closeIdx].start).trim() : '';
  }
  return { name, argsText, next: j };
}

/**
 * 主入口：解析一个文件模型的顶层结构。
 * opts: { isDef?: boolean }
 */
function parseFileModel(text, filePath, opts) {
  opts = opts || {};
  const lex = tokenize(text);
  const tokens = lex.tokens;
  const comments = lex.comments;
  const { matchOpen, matchClose } = computeMatches(tokens);
  const n = tokens.length;

  const model = {
    text: text || '',
    path: filePath || '',
    isDef: !!opts.isDef,
    tokens,
    comments,
    matchOpen,
    matchClose,
    imports: [],
    functions: [],
    types: new Map(),
    vars: [],
    varList: [],
    defines: new Map(),
    defImports: [],
    exportList: [],
    lambdas: [],
    topDeclRanges: [],
  };

  let i = 0;
  while (i < n) {
    const t = tokens[i];
    if (t.text === ';') { i++; continue; }
    if (t.text === '#') {
      // 跳过整行预处理指令
      const line = t.line;
      i++;
      while (i < n && tokens[i].line === line) i++;
      continue;
    }
    if (t.text === 'import') {
      const r = parseImportAt(tokens, i, text);
      if (r.import) model.imports.push(r.import);
      i = Math.max(i + 1, r.next);
      continue;
    }

    const declStartLine = t.line;
    const doc = docCommentBefore(text, declStartLine);
    const decorators = [];
    while (i < n && tokens[i].text === '@') {
      const d = parseDecoratorAt(tokens, i, text);
      decorators.push(d.name);
      i = d.next;
    }
    if (i >= n) break;

    let exported = false;
    let isAsync = false;
    let isStatic = false;
    let isExtern = false;
    // 处理 export { a, b }
    if (tokens[i].text === 'export') {
      if (i + 1 < n && tokens[i + 1].text === '{') {
        i++;
        i = parseExportList(model, tokens, i, text);
        continue;
      }
      exported = true;
      i++;
    }
    // 顶层修饰符（async/static/extern 可能出现在类型前）
    let mod = true;
    while (mod && i < n) {
      mod = false;
      const m = tokens[i].text;
      if (m === 'async') { isAsync = true; i++; mod = true; }
      else if (m === 'static') { isStatic = true; i++; mod = true; }
      else if (m === 'extern') { isExtern = true; i++; mod = true; }
      else if (m === 'export') { exported = true; i++; mod = true; }
    }
    if (i >= n) break;

    const cur = tokens[i];
    if (cur.text === 'struct' || cur.text === 'class' || cur.text === 'interface') {
      const r = parseClassDecl(model, tokens, i, text, matchClose, { exported, doc, decorators });
      if (r.type) {
        model.types.set(r.type.name, r.type);
        model.topDeclRanges.push({ kind: 'type', name: r.type.name, start: cur.start, end: tokens[Math.min(r.next, n) - 1].end });
      }
      i = r.next;
      continue;
    }
    if (cur.text === 'enum') {
      const r = parseEnumDecl(model, tokens, i, text, { exported, doc, decorators });
      if (r.type) {
        model.types.set(r.type.name, r.type);
        model.topDeclRanges.push({ kind: 'type', name: r.type.name, start: cur.start, end: tokens[Math.min(r.next, n) - 1].end });
      }
      i = r.next;
      continue;
    }
    if (cur.text === 'type') {
      const r = parseTypeAliasDecl(model, tokens, i, text, { exported, doc, decorators });
      if (r.type) {
        model.types.set(r.type.name, r.type);
        model.topDeclRanges.push({ kind: 'type', name: r.type.name, start: cur.start, end: tokens[Math.min(r.next, n) - 1].end });
      }
      i = r.next;
      continue;
    }
    if (cur.text === 'const') {
      const r = parseTopVarDecl(model, tokens, i, text, matchClose, { exported, doc, decorators, isStatic, isConst: true });
      i = Math.max(i + 1, r.next);
      continue;
    }

    // 顶层函数或变量
    const r = parseTopFuncOrVar(model, tokens, i, text, matchClose, {
      exported, doc, decorators, isAsync, isStatic, isExtern,
    });
    if (r.next <= i) i++;
    else i = r.next;
  }

  // 扫描预处理指令（#define/#const/#import）
  scanDirectives(model);
  // 扫描 lambda 体，供局部变量收集使用
  model.lambdas = findLambdas(model);

  return model;
}

function parseExportList(model, tokens, i, text) {
  // tokens[i] === '{'
  const n = tokens.length;
  let j = i;
  if (j < n && tokens[j].text === '{') j++;
  while (j < n && tokens[j].text !== '}') {
    if (tokens[j].kind === 'ident' || tokens[j].kind === 'keyword' || TYPE_KEYWORDS.has(tokens[j].text)) {
      const local = tokens[j].text;
      j++;
      let exported = local;
      if (j < n && tokens[j].text === 'as') {
        j++;
        if (j < n) { exported = tokens[j].text; j++; }
      }
      model.exportList.push({ local, exported });
    } else {
      j++;
    }
    if (j < n && tokens[j].text === ',') j++;
  }
  if (j < n && tokens[j].text === '}') j++;
  if (j < n && tokens[j].text === ';') j++;
  return j;
}

function scanDirectives(model) {
  const tokens = model.tokens;
  const text = model.text;
  const n = tokens.length;
  for (let i = 0; i < n; i++) {
    if (tokens[i].text !== '#') continue;
    const dir = tokens[i + 1];
    if (!dir) continue;
    const name = dir.text;
    const line = tokens[i].line;
    let endIdx = i + 2;
    while (endIdx < n && tokens[endIdx].line === line) endIdx++;
    const rest = tokens.slice(i + 2, endIdx);
    if (name === 'define' || name === 'const') {
      if (!rest.length) continue;
      const nameTok = rest[0];
      const valueToks = rest.slice(1);
      const valueText = valueToks.length
        ? text.slice(valueToks[0].start, valueToks[valueToks.length - 1].end).trim()
        : (name === 'define' ? '1' : '');
      model.defines.set(nameTok.text, {
        name: nameTok.text,
        kind: name === 'const' ? 'const' : 'define',
        valueText,
        range: { start: nameTok.start, end: nameTok.end },
        line,
      });
      // #define 的值如果引用了已有编译开关，也作为符号保留即可
    } else if (name === 'import') {
      if (rest.length && rest[0].kind === 'string') {
        model.defImports.push({
          path: rest[0].text.slice(1, -1),
          stringToken: rest[0],
          line,
        });
      }
    }
    i = Math.max(i, endIdx - 1);
  }
}

// 顶层变量声明（const i32 NAME = ...;）
function parseTopVarDecl(model, tokens, i, text, matchClose, flags) {
  const n = tokens.length;
  const startTok = tokens[i];
  let j = i;
  let isConst = flags.isConst;
  let isStatic = flags.isStatic;
  if (tokens[j] && tokens[j].text === 'const') { isConst = true; j++; }
  while (tokens[j] && tokens[j].text === 'static') { isStatic = true; j++; }

  let type = null;
  let name = '';
  let nameTok = null;
  let next = j;

  if (tokens[j] && tokens[j].text === 'auto') {
    j++;
    if (tokens[j] && tokens[j].kind === 'ident') {
      nameTok = tokens[j]; name = nameTok.text; j++;
    }
    if (tokens[j] && tokens[j].text === ':') {
      const tr = parseTypeRef(tokens, j + 1, n);
      if (tr) { type = tr.type; j = tr.next; }
    }
  } else {
    const tr = parseTypeRef(tokens, j, n);
    if (tr && tokens[tr.next] && tokens[tr.next].kind === 'ident') {
      type = tr.type;
      nameTok = tokens[tr.next]; name = nameTok.text;
      j = tr.next + 1;
    }
  }
  if (!nameTok) return { next: i + 1 };
  let initRange = null;
  if (tokens[j] && tokens[j].text === '=') {
    j++;
    const initStart = j;
    j = skipUntil(tokens, j, n, new Set([';']));
    initRange = [initStart, j];
  } else if (tokens[j] && tokens[j].text === '{') {
    const initStart = j;
    const close = matchClose[j] != null && matchClose[j] >= 0 ? matchClose[j] : j;
    initRange = [initStart, close + 1];
    j = close + 1;
  }
  if (tokens[j] && tokens[j].text === ';') j++;
  const v = {
    name,
    type: type || null,
    const: isConst,
    static: isStatic,
    initRange,
    doc: flags.doc,
    decorators: flags.decorators,
    export: flags.exported,
    range: { start: startTok.start, end: nameTok.end },
    nameRange: { start: nameTok.start, end: nameTok.end },
    model,
  };
  model.vars.push(v);
  model.topDeclRanges.push({ kind: 'var', name, start: startTok.start, end: nameTok.end });
  if (flags.exported) model.exportList.push({ local: name, exported: name });
  return { next: j };
}

function parseTopFuncOrVar(model, tokens, i, text, matchClose, flags) {
  const n = tokens.length;
  const startTok = tokens[i];

  // auto x = ...
  if (startTok.text === 'auto') {
    return parseTopVarDecl(model, tokens, i, text, matchClose, { ...flags, isConst: false });
  }

  // 返回类型（可能为 [T, error] 或普通类型）
  const tr = parseTypeRef(tokens, i, n);
  if (!tr) return { next: i + 1 };
  let j = tr.next;
  if (j >= n) return { next: j };

  // 自由运算符函数：Vec2 operator+(...)
  if (tokens[j].text === 'operator') {
    const opName = parseOperatorName(tokens, j + 1, n);
    const fd = parseFuncRest(model, tokens, j + opName.next, text, matchClose, {
      name: 'operator' + opName.symbol,
      returnType: tr.type,
      operator: opName.symbol,
      ...flags,
    });
    return finishFunc(model, fd, startTok, flags);
  }

  if (tokens[j].kind !== 'ident') {
    // 可能是 `T a, b;` 形式的全局变量或错误；跳过到分号
    return { next: skipStatement(tokens, j, n) };
  }

  const nameTok = tokens[j];
  let k = j + 1;
  let typeParams = [];
  if (tokens[k] && tokens[k].text === '<') {
    const tp = parseTypeParams(tokens, k, n);
    if (tp && tokens[tp.next] && tokens[tp.next].text === '(') {
      typeParams = tp.params;
      k = tp.next;
    }
  }
  if (tokens[k] && tokens[k].text === '(') {
    const fd = parseFuncRest(model, tokens, k, text, matchClose, {
      name: nameTok.text,
      returnType: tr.type,
      typeParams,
      ...flags,
    });
    fd.nameTok = nameTok;
    return finishFunc(model, fd, startTok, flags);
  }

  // 顶层变量（Type name [= expr] ;）
  let type = tr.type;
  let vName = nameTok.text;
  let vTok = nameTok;
  let m = k;
  // auto name: Type = expr;
  if (type === 'auto' && tokens[m] && tokens[m].text === ':') {
    const tr2 = parseTypeRef(tokens, m + 1, n);
    if (tr2) { type = tr2.type; m = tr2.next; }
  } else if (type === 'auto') {
    type = null;
  }
  let initRange = null;
  if (tokens[m] && tokens[m].text === '=') {
    m++;
    const initStart = m;
    m = skipUntil(tokens, m, n, new Set([';']));
    initRange = [initStart, m];
  } else if (tokens[m] && tokens[m].text === '{') {
    const close = matchClose[m] >= 0 ? matchClose[m] : m;
    initRange = [m, close + 1];
    m = close + 1;
  }
  if (tokens[m] && tokens[m].text === ';') m++;
  const v = {
    name: vName,
    type,
    const: false,
    static: !!flags.isStatic,
    initRange,
    doc: flags.doc,
    decorators: flags.decorators,
    export: flags.exported,
    range: { start: startTok.start, end: vTok.end },
    nameRange: { start: vTok.start, end: vTok.end },
    model,
  };
  model.vars.push(v);
  model.topDeclRanges.push({ kind: 'var', name: vName, start: startTok.start, end: vTok.end });
  if (flags.exported) model.exportList.push({ local: vName, exported: vName });
  return { next: m };
}

function parseOperatorName(tokens, i, end) {
  const n = end == null ? tokens.length : end;
  if (i >= n) return { symbol: '', next: i };
  if (tokens[i].text === '[' && tokens[i + 1] && tokens[i + 1].text === ']') {
    return { symbol: '[]', next: i + 2 };
  }
  if (tokens[i].text === '(' && tokens[i + 1] && tokens[i + 1].text === ')') {
    return { symbol: '()', next: i + 2 };
  }
  let sym = tokens[i].text;
  let j = i + 1;
  // `<<`/`>>` 被词法器拆成单字符
  if ((sym === '<' || sym === '>') && tokens[j] && tokens[j].text === sym) {
    sym += tokens[j].text;
    j++;
  }
  return { symbol: sym, next: j };
}

// 解析函数剩余部分：从 `(` 开始，返回 fd
function parseFuncRest(model, tokens, i, text, matchClose, info) {
  const n = tokens.length;
  const pr = parseParams(tokens, i, n, text);
  let j = pr.next;
  let isConstMethod = false;
  let isStatic = !!info.isStatic;
  let isAsync = !!info.isAsync;
  let isVirtual = false;
  let isOverride = false;
  let isFinal = false;
  let whereText = '';
  // 参数表后的修饰符
  while (j < n) {
    const x = tokens[j].text;
    if (x === 'const') { isConstMethod = true; j++; continue; }
    if (x === 'override') { isOverride = true; j++; continue; }
    if (x === 'final') { isFinal = true; j++; continue; }
    if (x === 'virtual') { isVirtual = true; j++; continue; }
    break;
  }
  if (tokens[j] && tokens[j].text === 'where') {
    const wStart = j;
    j++;
    while (j < n && tokens[j].text !== '{' && tokens[j].text !== ';') j++;
    whereText = text ? text.slice(tokens[wStart].start, tokens[j] ? tokens[j].start : tokens[wStart].start).trim() : '';
  }
  // 构造函数初始化列表 `: Base(...), field(...)`
  if (tokens[j] && tokens[j].text === ':') {
    j++;
    let depth = 0;
    while (j < n) {
      const x = tokens[j].text;
      if (x === '{' && depth === 0) break;
      if (x === ';' && depth === 0) break;
      if (x === '(' || x === '{') depth++;
      else if (x === ')' || x === '}') depth = Math.max(0, depth - 1);
      j++;
    }
  }
  let bodyStart = null;
  let bodyEnd = null;
  if (tokens[j] && tokens[j].text === '{') {
    bodyStart = tokens[j].start;
    const closeIdx = matchClose[j] >= 0 ? matchClose[j] : j;
    bodyEnd = tokens[closeIdx] ? tokens[closeIdx].end : tokens[j].end;
    j = closeIdx + 1;
  } else if (tokens[j] && tokens[j].text === ';') {
    j++;
  }

  return {
    name: info.name,
    returnType: info.returnType,
    params: pr.params,
    typeParams: info.typeParams || [],
    async: isAsync,
    static: isStatic,
    extern: !!info.isExtern,
    virtual: isVirtual,
    override: isOverride,
    final: isFinal,
    constMethod: isConstMethod,
    operator: info.operator || null,
    whereText,
    doc: info.doc || '',
    decorators: info.decorators || [],
    export: !!info.exported,
    access: info.access || 'public',
    isCtor: !!info.isCtor,
    isDtor: !!info.isDtor,
    receiver: info.receiver || null,
    bodyStart,
    bodyEnd,
    range: { start: info.startOffset != null ? info.startOffset : (tokens[i] ? tokens[i].start : 0), end: tokens[Math.min(Math.max(j - 1, 0), n - 1)] ? tokens[Math.min(Math.max(j - 1, 0), n - 1)].end : 0 },
  };
}

function finishFunc(model, fd, startTok, flags) {
  if (flags.isAsync) fd.async = true;
  if (flags.isStatic) fd.static = true;
  if (flags.isExtern) fd.extern = true;
  if (flags.exported) fd.export = true;
  const nameTok = fd.nameTok || null;
  fd.range = { start: startTok.start, end: fd.bodyEnd != null ? fd.bodyEnd : (nameTok ? nameTok.end : startTok.end) };
  fd.nameRange = nameTok ? { start: nameTok.start, end: nameTok.end } : null;
  model.functions.push(fd);
  model.topDeclRanges.push({ kind: 'function', name: fd.name, start: startTok.start, end: fd.range.end });
  if (flags.exported) model.exportList.push({ local: fd.name, exported: fd.name });
  const next = fd.bodyStart != null ? findNextTokenIndexAfterOffset(model.tokens, fd.bodyEnd) : findNextTokenIndexAfterOffset(model.tokens, fd.range.end);
  return { next: next > 0 ? next : 0 };
}

function findNextTokenIndexAfterOffset(tokens, offset) {
  // 返回第一个 start >= offset 的 token 下标
  let lo = 0;
  let hi = tokens.length;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (tokens[mid].start < offset) lo = mid + 1;
    else hi = mid;
  }
  return lo;
}

function parseClassDecl(model, tokens, i, text, matchClose, flags) {
  const n = tokens.length;
  const kindTok = tokens[i];
  const kind = kindTok.text;
  let j = i + 1;
  if (!tokens[j] || tokens[j].kind !== 'ident') return { type: null, next: i + 1 };
  const nameTok = tokens[j];
  const type = {
    kind,
    name: nameTok.text,
    typeParams: [],
    base: null,
    interfaces: [],
    whereText: '',
    fields: [],
    methods: [],
    constructors: [],
    destructor: null,
    enumMembers: [],
    underlying: null,
    aliasTarget: null,
    export: !!flags.exported,
    doc: flags.doc || '',
    decorators: flags.decorators || [],
    nameRange: { start: nameTok.start, end: nameTok.end },
    range: { start: kindTok.start, end: nameTok.end },
    model,
  };
  j++;
  if (tokens[j] && tokens[j].text === '<') {
    const tp = parseTypeParams(tokens, j, n);
    if (tp) { type.typeParams = tp.params; j = tp.next; }
  }
  if (tokens[j] && tokens[j].text === ':') {
    j++;
    if (kind === 'class') {
      const tr = parseTypeRef(tokens, j, n);
      if (tr) { type.base = tr.type; j = tr.next; }
      while (tokens[j] && tokens[j].text === ',') {
        j++;
        const extra = parseTypeRef(tokens, j, n);
        if (!extra) break;
        j = extra.next;
      }
    } else {
      while (j < n && tokens[j].text !== '{' && tokens[j].text !== ';' && tokens[j].text !== 'impl' && tokens[j].text !== 'where') j++;
    }
  }
  if (tokens[j] && tokens[j].text === 'impl') {
    j++;
    if (tokens[j] && tokens[j].text === ':') j++;
    while (j < n && tokens[j].text !== '{' && tokens[j].text !== ';' && tokens[j].text !== 'where') {
      if (tokens[j].text === ',') { j++; continue; }
      const tr = parseTypeRef(tokens, j, n);
      if (!tr) { j++; continue; }
      type.interfaces.push(tr.type);
      j = tr.next;
    }
  }
  if (tokens[j] && tokens[j].text === 'where') {
    const wStart = j;
    j++;
    while (j < n && tokens[j].text !== '{' && tokens[j].text !== ';') j++;
    type.whereText = text ? text.slice(tokens[wStart].start, tokens[j] ? tokens[j].start : tokens[wStart].start).trim() : '';
  }
  if (!tokens[j] || tokens[j].text !== '{') {
    if (tokens[j] && tokens[j].text === ';') j++;
    return { type, next: j };
  }
  const openIdx = j;
  const closeIdx = matchClose[openIdx] >= 0 ? matchClose[openIdx] : n - 1;
  type.range = { start: kindTok.start, end: tokens[Math.min(closeIdx, n - 1)].end };
  j++;
  let access = kind === 'class' ? 'private' : 'public';

  while (j < closeIdx) {
    if (tokens[j].text === ';') { j++; continue; }
    const memberStartTok = tokens[j];
    const memberDoc = docCommentBefore(text, memberStartTok.line);
    const memberDecorators = [];
    while (j < closeIdx && tokens[j].text === '@') {
      const d = parseDecoratorAt(tokens, j, text);
      memberDecorators.push(d.name);
      j = d.next;
    }
    if (j >= closeIdx) break;
    // 访问修饰符标签
    if ((tokens[j].text === 'public' || tokens[j].text === 'protected' || tokens[j].text === 'private') && tokens[j + 1] && tokens[j + 1].text === ':') {
      access = tokens[j].text;
      j += 2;
      continue;
    }
    if (tokens[j].text === 'init' && tokens[j + 1] && tokens[j + 1].text === '{') {
      const close = matchClose[j + 1] >= 0 ? matchClose[j + 1] : closeIdx;
      j = close + 1;
      continue;
    }
    let isStatic = false;
    let isVirtual = false;
    let isOverride = false;
    let isFinal = false;
    let isAsync = false;
    while (j < closeIdx) {
      const m = tokens[j].text;
      if (m === 'static') { isStatic = true; j++; continue; }
      if (m === 'virtual') { isVirtual = true; j++; continue; }
      if (m === 'override') { isOverride = true; j++; continue; }
      if (m === 'final') { isFinal = true; j++; continue; }
      if (m === 'async') { isAsync = true; j++; continue; }
      break;
    }
    if (j >= closeIdx) break;

    // 析构函数 ~Name()
    if (tokens[j].text === '~') {
      j++;
      let dn = '';
      if (tokens[j] && tokens[j].kind === 'ident') { dn = tokens[j].text; j++; }
      if (tokens[j] && tokens[j].text === '(') {
        const fd = parseFuncRest(model, tokens, j, text, matchClose, {
          name: '~' + dn, returnType: 'void', params: [], doc: memberDoc, decorators: memberDecorators,
          access, isDtor: true, receiver: type.name, startOffset: memberStartTok.start,
        });
        fd.nameRange = { start: memberStartTok.start, end: memberStartTok.end };
        fd.doc = memberDoc;
        type.destructor = fd;
        j = findNextTokenIndexAfterOffset(tokens, fd.range.end);
      } else {
        j = skipStatement(tokens, j, closeIdx);
      }
      continue;
    }

    // 构造函数：ClassName(...)
    if (tokens[j].kind === 'ident' && tokens[j].text === type.name && tokens[j + 1] && tokens[j + 1].text === '(') {
      const ctorNameTok = tokens[j];
      const fd = parseFuncRest(model, tokens, j + 1, text, matchClose, {
        name: type.name, returnType: type.name, typeParams: [], doc: memberDoc, decorators: memberDecorators,
        access, isCtor: true, receiver: type.name, static: isStatic, startOffset: memberStartTok.start,
      });
      fd.nameRange = { start: ctorNameTok.start, end: ctorNameTok.end };
      fd.range = { start: memberStartTok.start, end: fd.bodyStart != null ? fd.bodyEnd : ctorNameTok.end };
      fd.doc = memberDoc;
      type.constructors.push(fd);
      j = findNextTokenIndexAfterOffset(tokens, fd.range.end);
      continue;
    }

    // 其余成员（字段或方法）
    // 可能是 operator 方法：先解析返回类型再遇到 operator
    const tr = parseTypeRef(tokens, j, closeIdx);
    if (!tr) { j++; continue; }
    let k = tr.next;
    if (k >= closeIdx) break;

    let methodName = null;
    let operator = null;
    let nameTok = null;
    if (tokens[k].text === 'operator') {
      const op = parseOperatorName(tokens, k + 1, closeIdx);
      operator = op.symbol;
      methodName = 'operator' + op.symbol;
      k = op.next;
      if (!tokens[k] || tokens[k].text !== '(') { j = skipStatement(tokens, k, closeIdx); continue; }
      const fd = parseFuncRest(model, tokens, k, text, matchClose, {
        name: methodName, returnType: tr.type, operator, doc: memberDoc, decorators: memberDecorators,
        access, static: isStatic, async: isAsync, startOffset: memberStartTok.start,
      });
      fd.range = { start: memberStartTok.start, end: fd.bodyStart != null ? fd.bodyEnd : fd.nameRange?.end || memberStartTok.end };
      fd.doc = memberDoc;
      fd.nameRange = { start: tokens[k].start, end: tokens[k].start };
      type.methods.push(fd);
      j = findNextTokenIndexAfterOffset(tokens, fd.range.end);
      continue;
    }

    if (tokens[k].kind === 'ident') {
      nameTok = tokens[k];
      methodName = nameTok.text;
      k++;
    } else {
      // 非字段/方法（可能是未知语法），跳过一句
      j = skipStatement(tokens, j, closeIdx);
      continue;
    }

    let typeParams = [];
    if (tokens[k] && tokens[k].text === '<') {
      const tp = parseTypeParams(tokens, k, closeIdx);
      if (tp && tokens[tp.next] && tokens[tp.next].text === '(') {
        typeParams = tp.params;
        k = tp.next;
      }
    }

    if (tokens[k] && tokens[k].text === '(') {
      const fd = parseFuncRest(model, tokens, k, text, matchClose, {
        name: methodName, returnType: tr.type, typeParams, doc: memberDoc, decorators: memberDecorators,
        access, static: isStatic, async: isAsync, startOffset: memberStartTok.start,
      });
      fd.virtual = isVirtual;
      fd.override = isOverride;
      fd.final = isFinal;
      fd.nameRange = nameTok ? { start: nameTok.start, end: nameTok.end } : null;
      fd.range = { start: memberStartTok.start, end: fd.bodyStart != null ? fd.bodyEnd : (nameTok ? nameTok.end : memberStartTok.end) };
      fd.doc = memberDoc;
      type.methods.push(fd);
      j = findNextTokenIndexAfterOffset(tokens, fd.range.end);
      continue;
    }

    // 字段声明：Type name [= init] [tag] [, name2 ...];
    let fieldNameTok = nameTok;
    while (fieldNameTok) {
      let endField = fieldNameTok;
      let p = k;
      if (tokens[p] && tokens[p].text === '=') {
        const stop = skipUntil(tokens, p + 1, closeIdx, new Set([',', ';']));
        if (tokens[stop]) endField = tokens[stop - 1] || endField;
        p = stop;
      }
      let tag = null;
      if (tokens[p] && tokens[p].kind === 'template') {
        tag = tokens[p].text;
        endField = tokens[p];
        p++;
      }
      const f = {
        name: fieldNameTok.text,
        type: tr.type,
        access,
        static: isStatic,
        doc: memberDoc,
        decorators: memberDecorators,
        tag,
        nameRange: { start: fieldNameTok.start, end: fieldNameTok.end },
        range: { start: memberStartTok.start, end: endField.end },
      };
      type.fields.push(f);
      if (tokens[p] && tokens[p].text === ',') {
        p++;
        if (tokens[p] && tokens[p].kind === 'ident') {
          fieldNameTok = tokens[p];
          p++;
          k = p;
          continue;
        }
      }
      j = tokens[p] && tokens[p].text === ';' ? p + 1 : p;
      break;
    }
  }
  return { type, next: Math.min(closeIdx + 1, n) };
}

function parseEnumDecl(model, tokens, i, text, flags) {
  const n = tokens.length;
  const startTok = tokens[i];
  let j = i + 1;
  if (!tokens[j] || tokens[j].kind !== 'ident') return { type: null, next: i + 1 };
  const nameTok = tokens[j];
  const type = {
    kind: 'enum',
    name: nameTok.text,
    typeParams: [],
    base: null,
    interfaces: [],
    whereText: '',
    fields: [],
    methods: [],
    constructors: [],
    destructor: null,
    enumMembers: [],
    underlying: null,
    aliasTarget: null,
    export: !!flags.exported,
    doc: flags.doc || '',
    decorators: flags.decorators || [],
    nameRange: { start: nameTok.start, end: nameTok.end },
    range: { start: startTok.start, end: nameTok.end },
    model,
  };
  j++;
  if (tokens[j] && tokens[j].text === ':') {
    const tr = parseTypeRef(tokens, j + 1, n);
    if (tr) { type.underlying = tr.type; j = tr.next; }
  }
  if (!tokens[j] || tokens[j].text !== '{') return { type, next: j };
  j++;
  while (j < n && tokens[j].text !== '}') {
    if (tokens[j].text === ',') { j++; continue; }
    if (tokens[j].kind !== 'ident') { j++; continue; }
    const mTok = tokens[j];
    const mDoc = docCommentBefore(text, mTok.line);
    j++;
    let valueText = null;
    if (tokens[j] && tokens[j].text === '=') {
      j++;
      const vStart = j;
      while (j < n && tokens[j].text !== ',' && tokens[j].text !== '}') j++;
      if (text && j > vStart) valueText = text.slice(tokens[vStart].start, tokens[j - 1].end).trim();
    }
    type.enumMembers.push({
      name: mTok.text,
      valueText,
      doc: mDoc,
      nameRange: { start: mTok.start, end: mTok.end },
      range: { start: mTok.start, end: mTok.end },
    });
    if (tokens[j] && tokens[j].text === ',') j++;
  }
  if (tokens[j] && tokens[j].text === '}') { type.range.end = tokens[j].end; j++; }
  if (tokens[j] && tokens[j].text === ';') j++;
  return { type, next: j };
}

function parseTypeAliasDecl(model, tokens, i, text, flags) {
  const n = tokens.length;
  const startTok = tokens[i];
  let j = i + 1;
  if (!tokens[j] || tokens[j].kind !== 'ident') return { type: null, next: i + 1 };
  const nameTok = tokens[j];
  j++;
  const type = {
    kind: 'alias',
    name: nameTok.text,
    typeParams: [],
    base: null,
    interfaces: [],
    whereText: '',
    fields: [],
    methods: [],
    constructors: [],
    destructor: null,
    enumMembers: [],
    underlying: null,
    aliasTarget: null,
    export: !!flags.exported,
    doc: flags.doc || '',
    decorators: flags.decorators || [],
    nameRange: { start: nameTok.start, end: nameTok.end },
    range: { start: startTok.start, end: nameTok.end },
    model,
  };
  if (tokens[j] && tokens[j].text === '<') {
    const tp = parseTypeParams(tokens, j, n);
    if (tp) { type.typeParams = tp.params; j = tp.next; }
  }
  if (tokens[j] && tokens[j].text === '=') {
    const tr = parseTypeRef(tokens, j + 1, n);
    if (tr) { type.aliasTarget = tr.type; j = tr.next; }
  }
  type.range.end = tokens[Math.min(j, n - 1)] ? tokens[Math.min(j, n - 1)].end : nameTok.end;
  if (tokens[j] && tokens[j].text === ';') j++;
  return { type, next: j };
}

// 查找 lambda 表达式： [capture](params) [-> Ret] { body }
function findLambdas(model) {
  const tokens = model.tokens;
  const text = model.text;
  const out = [];
  const n = tokens.length;
  for (let i = 0; i < n; i++) {
    if (tokens[i].text !== '[') continue;
    // 粗略判断前方是否是表达式边界（避免数组下标）
    const prev = tokens[i - 1];
    if (prev) {
      const p = prev.text;
      const exprEnders = [')', ']', '}'];
      if (prev.kind === 'ident' || prev.kind === 'number' || prev.kind === 'string' || prev.kind === 'char' || prev.kind === 'template' || exprEnders.includes(p) || p === 'true' || p === 'false' || p === 'nil' || p === 'this') {
        continue;
      }
    }
    const capClose = model.matchClose[i];
    if (capClose < 0 || !tokens[capClose + 1] || tokens[capClose + 1].text !== '(') continue;
    const paramOpen = capClose + 1;
    const paramClose = model.matchClose[paramOpen];
    if (paramClose < 0) continue;
    let j = paramClose + 1;
    let retType = null;
    if (tokens[j] && tokens[j].text === '->') {
      const tr = parseTypeRef(tokens, j + 1, n);
      if (tr) { retType = tr.type; j = tr.next; }
    }
    if (!tokens[j] || tokens[j].text !== '{') continue;
    const bodyClose = model.matchClose[j];
    if (bodyClose < 0) continue;
    const pr = parseParams(tokens, paramOpen, n, text);
    out.push({
      params: pr.params,
      returnType: retType,
      bodyStart: tokens[j].start,
      bodyEnd: tokens[bodyClose].end,
      start: tokens[i].start,
      end: tokens[bodyClose].end,
    });
  }
  return out;
}

module.exports = {
  computeMatches,
  skipBalanced,
  parseTypeRef,
  parseTypeParams,
  parseParams,
  parseFileModel,
  docCommentBefore,
  findNextTokenIndexAfterOffset,
};
