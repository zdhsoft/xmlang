// xmcpp 语言智能提示扩展：补全、悬停、签名帮助、跳转定义。
// 全部上下文分析复用 lib/ 中纯 JS 的轻量词法/语法/作用域引擎，无需外部语言服务器。
'use strict';

const vscode = require('vscode');
const fs = require('fs');
const path = require('path');

const builtins = require('./lib/builtins');
const typeUtils = require('./lib/typeUtils');
const { Workspace } = require('./lib/workspace');
const scope = require('./lib/scope');

const XMCPP_SELECTOR = [{ language: 'xmcpp' }, { language: 'xmcpp-def' }];
const TRIGGER_CHARS = ['.', '>', ':', '#', '@', '<', '(', ','];
const MEMBER_ACCESSORS = new Set(['.', '->', '?.', '::']);

let workspaceInstance = null;

function getWorkspace() {
  if (!workspaceInstance) {
    const roots = (vscode.workspace.workspaceFolders || []).map((f) => f.uri.fsPath);
    workspaceInstance = new Workspace(roots);
  }
  return workspaceInstance;
}

function getFilePath(document) {
  return document.uri && document.uri.scheme === 'file' ? document.uri.fsPath : (document.fileName || '');
}

// 按 (路径, 版本号) 缓存文档模型，避免每次按键重复解析
const modelCache = new Map();

function getModel(document) {
  const filePath = getFilePath(document);
  const key = `${document.uri ? document.uri.toString() : filePath}@${document.version}`;
  const hit = modelCache.get(key);
  if (hit) return hit;
  // 清理同一文档的旧版本缓存
  for (const k of modelCache.keys()) {
    if (k.startsWith(`${document.uri ? document.uri.toString() : filePath}@`) && k !== key) modelCache.delete(k);
  }
  const model = getWorkspace().moduleForDocument(document.getText(), filePath);
  modelCache.set(key, model);
  return model;
}

// 读取文件文本（优先命中已打开的编辑器内存文本）
function readFileText(absPath) {
  const doc = vscode.workspace.textDocuments.find((d) => d.uri && d.uri.scheme === 'file' && d.uri.fsPath === absPath);
  if (doc) return doc.getText();
  try {
    return fs.readFileSync(absPath, 'utf8');
  } catch (_) {
    return null;
  }
}

function inCommentOrString(model, offset) {
  for (const c of model.comments || []) {
    if (offset >= c.start && offset <= c.end) return true;
  }
  return false;
}

function tokenIndexAt(model, offset) {
  for (let i = 0; i < model.tokens.length; i++) {
    const t = model.tokens[i];
    if (offset >= t.start && offset <= t.end) return i;
  }
  return -1;
}

function lastTokenBefore(model, offset) {
  const tokens = model.tokens;
  let lo = 0;
  let hi = tokens.length - 1;
  let ans = -1;
  while (lo <= hi) {
    const mid = (lo + hi) >> 1;
    if (tokens[mid].end <= offset) {
      ans = mid;
      lo = mid + 1;
    } else {
      hi = mid - 1;
    }
  }
  return ans;
}

function wordBefore(text, offset) {
  let start = offset;
  while (start > 0 && /[A-Za-z0-9_]/.test(text[start - 1])) start--;
  return { word: text.slice(start, offset), start };
}

function vscodeKind(kind) {
  switch (kind) {
    case 'function': return vscode.CompletionItemKind.Function;
    case 'method': return vscode.CompletionItemKind.Method;
    case 'field': return vscode.CompletionItemKind.Field;
    case 'variable': return vscode.CompletionItemKind.Variable;
    case 'constant': return vscode.CompletionItemKind.Constant;
    case 'class': return vscode.CompletionItemKind.Class;
    case 'struct': return vscode.CompletionItemKind.Struct;
    case 'interface': return vscode.CompletionItemKind.Interface;
    case 'enum': return vscode.CompletionItemKind.Enum;
    case 'enumMember': return vscode.CompletionItemKind.EnumMember;
    case 'constructor': return vscode.CompletionItemKind.Constructor;
    case 'module':
    case 'namespace': return vscode.CompletionItemKind.Module;
    case 'keyword': return vscode.CompletionItemKind.Keyword;
    case 'type': return vscode.CompletionItemKind.TypeParameter;
    case 'constraint': return vscode.CompletionItemKind.TypeParameter;
    case 'decorator': return vscode.CompletionItemKind.Decorator;
    case 'directive': return vscode.CompletionItemKind.Keyword;
    case 'operator': return vscode.CompletionItemKind.Operator;
    default: return vscode.CompletionItemKind.Text;
  }
}

function buildCallSnippet(name, params) {
  if (!params || !params.length) return `${name}()$0`;
  const parts = [];
  let idx = 1;
  for (const p of params) {
    const ph = p.variadic ? `...${p.name || 'args'}` : (p.name || 'arg');
    parts.push(`\${${idx}:${ph}}`);
    idx++;
  }
  return `${name}(${parts.join(', ')})$0`;
}

function hoverMarkdown(detail, documentation) {
  const parts = [];
  if (detail) parts.push('```xmcpp\n' + detail + '\n```');
  if (documentation) parts.push(documentation);
  return new vscode.MarkdownString(parts.join('\n\n'));
}

function sortPriority(kind) {
  switch (kind) {
    case 'variable': return '0';
    case 'field': return '0';
    case 'function': return '1';
    case 'method': return '1';
    case 'class': case 'struct': case 'interface': case 'enum': case 'alias': return '2';
    case 'module': case 'namespace': return '3';
    case 'constant': return '4';
    case 'type': return '5';
    case 'keyword': return '6';
    default: return '7';
  }
}

// ---------------------------------------------------------------------------
// Completion
// ---------------------------------------------------------------------------

class XmcppCompletionProvider {
  provideCompletionItems(document, position) {
    const model = getModel(document);
    const offset = document.offsetAt(position);
    if (inCommentOrString(model, offset)) return [];

    const text = document.getText();
    const lineStart = text.lastIndexOf('\n', offset - 1) + 1;
    const lineText = text.slice(lineStart, offset);

    // 1) 预处理指令补全 `#`
    if (/^\s*#[A-Za-z_]*$/.test(lineText)) return this.directiveCompletions();
    // `#import "..."` 的 .def 文件路径补全
    const defImport = lineText.match(/^\s*#import\s+"([^"]*)$/);
    if (defImport) return this.defFileCompletions(document, defImport[1]);

    // 2) 装饰器补全 `@`
    if (/^\s*@[A-Za-z_]*$/.test(lineText)) return this.decoratorCompletions();

    // 3) `import ` 路径补全
    if (/^\s*import\s+$/.test(lineText)) return this.importSpecCompletions(document);

    // 4) 成员访问补全（`.` / `->` / `?.` / `::`）
    const memberItems = this.memberCompletions(text, model, offset);
    if (memberItems) return memberItems;

    // 5) 标识符补全
    return this.identifierCompletions(document, text, model, offset);
  }

  directiveCompletions() {
    return builtins.DIRECTIVES.map((d) => {
      const item = new vscode.CompletionItem(d.label.slice(1), vscode.CompletionItemKind.Keyword);
      item.detail = d.detail;
      item.documentation = new vscode.MarkdownString(d.documentation);
      item.filterText = d.label;
      item.insertText = d.label.slice(1);
      item.sortText = '0' + d.label;
      return item;
    });
  }

  decoratorCompletions() {
    return builtins.DECORATORS.map((d) => {
      const item = new vscode.CompletionItem(d.name, vscode.CompletionItemKind.Decorator);
      item.detail = d.detail;
      item.documentation = new vscode.MarkdownString(d.documentation);
      item.insertText = d.args ? new vscode.SnippetString(`${d.name}(\${1:value})$0`) : d.name;
      return item;
    });
  }

  defFileCompletions(document, partial) {
    const baseDir = path.dirname(getFilePath(document));
    const dir = partial.includes('/') ? path.resolve(baseDir, path.dirname(partial)) : baseDir;
    const prefix = partial.includes('/') ? path.basename(partial) : partial;
    const out = [];
    try {
      for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
        if (ent.isFile() && ent.name.endsWith('.def') && ent.name.startsWith(prefix)) {
          out.push(new vscode.CompletionItem(ent.name, vscode.CompletionItemKind.File));
        }
      }
    } catch (_) { /* ignore */ }
    return out;
  }

  importSpecCompletions(document) {
    const out = [];
    const seen = new Set();
    const add = (item) => {
      if (seen.has(item.label)) return;
      seen.add(item.label);
      out.push(item);
    };
    for (const meta of builtins.listStdModules()) {
      const item = new vscode.CompletionItem(meta.name, vscode.CompletionItemKind.Module);
      item.detail = meta.detail || '';
      item.documentation = new vscode.MarkdownString(meta.documentation || '');
      add(item);
    }
    const stdItem = new vscode.CompletionItem('std', vscode.CompletionItemKind.Module);
    stdItem.detail = '标准库命名空间';
    add(stdItem);
    const baseDir = path.dirname(getFilePath(document));
    if (baseDir) {
      try {
        for (const ent of fs.readdirSync(baseDir, { withFileTypes: true })) {
          if (ent.isFile() && ent.name.endsWith('.xmcpp')) {
            const name = ent.name.slice(0, -'.xmcpp'.length);
            const item = new vscode.CompletionItem(name, vscode.CompletionItemKind.File);
            item.insertText = `"./${name}"`;
            add(item);
          }
        }
      } catch (_) { /* ignore */ }
    }
    return out;
  }

  memberCompletions(text, model, offset) {
    const { start: wordStart } = wordBefore(text, offset);
    // 跳过成员名前的空白，检查紧邻的访问符
    let p = wordStart;
    while (p > 0 && (text[p - 1] === ' ' || text[p - 1] === '\t')) p--;
    const beforeText = text.slice(0, p);
    let accLen = 0;
    if (beforeText.endsWith('->') || beforeText.endsWith('?.')) accLen = 2;
    else if (beforeText.endsWith('.') || beforeText.endsWith('::')) accLen = 1;
    if (!accLen) return null;

    const accessorIdx = p - accLen;
    const dotIdx = lastTokenBefore(model, p);
    if (dotIdx < 0 || !MEMBER_ACCESSORS.has(model.tokens[dotIdx].text)) return null;

    const recv = scope.receiverTypeBeforeDot(model, dotIdx);
    if (!recv || !recv.type) return [];
    const members = scope.listTypeMembers(model, recv.type);
    const isNamespace = String(recv.type).startsWith('__namespace__');
    const out = [];
    for (const m of members) {
      let kind = m.kind;
      if (isNamespace && (kind === 'function' || kind === 'method')) kind = 'function';
      else if (isNamespace && kind !== 'module' && kind !== 'class' && kind !== 'struct' && kind !== 'interface' && kind !== 'enum') kind = 'function';
      const item = new vscode.CompletionItem(m.name, vscodeKind(kind));
      item.detail = m.detail || '';
      if (m.documentation) item.documentation = new vscode.MarkdownString(m.documentation);
      if (!isNamespace && m.insertParams && Array.isArray(m.params) && m.params.length) {
        item.insertText = new vscode.SnippetString(buildCallSnippet(m.name, m.params));
        item.kind = vscode.CompletionItemKind.Method;
      } else {
        item.insertText = m.name;
      }
      if (m.access && m.access !== 'public') item.detail = `${item.detail}（${m.access}）`.trim();
      item.sortText = (kind === 'field' ? '0' : '1') + m.name;
      out.push(item);
    }
    return out;
  }

  identifierCompletions(document, text, model, offset) {
    const afterChar = text[offset] || '';
    const out = [];
    const seen = new Set();
    const syms = scope.visibleSymbolsAt(model, offset);

    const addUnique = (item) => {
      if (seen.has(item.label)) return;
      seen.add(item.label);
      out.push(item);
    };

    for (const s of syms) {
      if (seen.has(s.name)) continue;
      const kind = s.kind || 'variable';
      const item = new vscode.CompletionItem(s.name, vscodeKind(kind));
      item.detail = s.detail || '';
      if (s.documentation) item.documentation = new vscode.MarkdownString(s.documentation);

      if ((kind === 'function' || kind === 'method' || kind === 'constructor')) {
        const params = s.params || (s.sig && s.sig.params) || [];
        if (params.length && afterChar !== '(') {
          item.insertText = new vscode.SnippetString(buildCallSnippet(s.name, params));
        } else {
          item.insertText = s.name;
        }
        const ovs = (s.sig && s.sig.overloads) || [];
        if (ovs.length > 1) {
          item.documentation = new vscode.MarkdownString(ovs.map((ov) => '```xmcpp\n' + (ov.signature || ov.detail || '') + '\n```' + (ov.documentation ? '\n\n' + ov.documentation : '')).join('\n\n---\n\n'));
        }
      } else {
        item.insertText = s.name;
      }
      item.sortText = sortPriority(kind) + s.name;
      addUnique(item);
    }

    // 关键字补全（排在后面）
    for (const kw of builtins.KEYWORDS) {
      if (seen.has(kw.label)) continue;
      const item = new vscode.CompletionItem(kw.label, vscode.CompletionItemKind.Keyword);
      item.detail = kw.detail || '';
      item.documentation = new vscode.MarkdownString(kw.documentation || '');
      item.sortText = sortPriority('keyword') + kw.label;
      addUnique(item);
    }
    return out;
  }
}

// ---------------------------------------------------------------------------
// Hover
// ---------------------------------------------------------------------------

class XmcppHoverProvider {
  provideHover(document, position) {
    const model = getModel(document);
    const offset = document.offsetAt(position);
    if (inCommentOrString(model, offset)) return null;

    const idx = tokenIndexAt(model, offset);
    if (idx < 0) return null;
    const tk = model.tokens[idx];
    if (tk.kind !== 'ident' && tk.kind !== 'keyword') return null;

    const name = tk.text;
    const range = new vscode.Range(document.positionAt(tk.start), document.positionAt(tk.end));

    // 1) 成员访问（前一个 token 是 . / -> / ?. / ::）
    const prevIdx = idx - 1;
    if (prevIdx >= 0 && MEMBER_ACCESSORS.has(model.tokens[prevIdx].text)) {
      const recv = scope.receiverTypeBeforeDot(model, prevIdx);
      if (recv && recv.type) {
        const members = scope.listTypeMembers(model, recv.type);
        const m = members.find((x) => x.name === name);
        if (m) return new vscode.Hover(hoverMarkdown(m.detail, m.documentation), range);
        const mr = scope.resolveMemberType(model, recv.type, name, { pointer: model.tokens[prevIdx].text === '->' });
        if (mr) return new vscode.Hover(hoverMarkdown(mr.detail || mr.signature, mr.documentation), range);
      }
    }

    // 2) 关键字 / 内建类型 / 内建函数 / 预定义常量 / 约束
    if (builtins.KEYWORD_MAP.has(name)) {
      const k = builtins.KEYWORD_MAP.get(name);
      return new vscode.Hover(hoverMarkdown(k.label, k.documentation), range);
    }
    if (builtins.TYPE_MAP.has(name)) {
      const t = builtins.TYPE_MAP.get(name);
      return new vscode.Hover(hoverMarkdown(t.label, t.documentation), range);
    }
    if (builtins.BUILTIN_FUNCTION_MAP.has(name)) {
      const f = builtins.BUILTIN_FUNCTION_MAP.get(name);
      return new vscode.Hover(hoverMarkdown(f.signature, f.documentation), range);
    }
    if (builtins.PREDEFINED_MAP.has(name)) {
      const c = builtins.PREDEFINED_MAP.get(name);
      return new vscode.Hover(hoverMarkdown(c.label, c.documentation), range);
    }
    if (builtins.CONSTRAINT_MAP.has(name)) {
      const c = builtins.CONSTRAINT_MAP.get(name);
      return new vscode.Hover(hoverMarkdown(c.label, c.documentation), range);
    }

    // 3) 作用域解析
    const sym = scope.resolveIdentifier(model, name, tk.start);
    if (!sym) return null;
    if (sym.decl && ['class', 'struct', 'interface', 'enum', 'alias'].includes(sym.kind)) {
      return new vscode.Hover(this.typeHoverMarkdown(sym, sym.decl), range);
    }
    if (sym.kind === 'function' || sym.kind === 'method' || sym.kind === 'constructor') {
      return new vscode.Hover(this.funcHoverMarkdown(sym), range);
    }
    const detail = sym.detail || `${sym.type || 'unknown'} ${name}`;
    const doc = sym.documentation || (sym.isLocal ? (sym.param ? '局部参数' : '局部变量') : '');
    return new vscode.Hover(hoverMarkdown(detail, doc), range);
  }

  funcHoverMarkdown(sym) {
    const list = sym.overloads && sym.overloads.length ? sym.overloads : [sym];
    const blocks = [];
    for (const ov of list) {
      const sig = ov.signature || `${ov.returnType || ov.type || 'unknown'} ${ov.name}(${(ov.params || []).map((p) => `${p.type} ${p.name}`).join(', ')})`;
      blocks.push('```xmcpp\n' + sig + '\n```');
      if (ov.documentation) blocks.push(ov.documentation);
    }
    return new vscode.MarkdownString(blocks.join('\n\n---\n\n'));
  }

  typeHoverMarkdown(sym, decl) {
    const md = [];
    const kindLabel = { class: '类', struct: '结构体', interface: '接口', enum: '枚举', alias: '类型别名' }[decl.kind] || '类型';
    const tparams = decl.typeParams && decl.typeParams.length ? `<${decl.typeParams.map((p) => p.name).join(', ')}>` : '';
    let header = `${kindLabel} ${decl.name}${tparams}`;
    if (decl.base) header += ` : ${decl.base}`;
    if (decl.interfaces && decl.interfaces.length) header += (decl.base ? ', ' : ' : ') + decl.interfaces.join(', ');
    if (decl.kind === 'alias' && decl.aliasTarget) header += ` = ${decl.aliasTarget}`;
    md.push('```xmcpp\n' + header + '\n```');
    if (decl.doc || sym.documentation) md.push(decl.doc || sym.documentation);

    if (decl.kind === 'enum' && decl.enumMembers && decl.enumMembers.length) {
      md.push('**成员**：' + decl.enumMembers.map((m) => `${m.name}${m.valueText != null ? ' = ' + m.valueText : ''}`).join(', '));
    } else if (decl.fields && decl.fields.length) {
      md.push('**字段**：\n' + decl.fields.slice(0, 15).map((f) => `- \`${f.type} ${f.name}\`${f.doc ? '：' + f.doc.split('\n')[0] : ''}`).join('\n'));
    }
    if (decl.constructors && decl.constructors.length) {
      md.push('**构造函数**：\n' + decl.constructors.slice(0, 6).map((c) => '- `' + (c.signature || c.name + '()') + '`').join('\n'));
    }
    if (decl.methods && decl.methods.length) {
      md.push('**方法**：\n' + decl.methods.slice(0, 15).map((m) => '- `' + (m.signature || m.name) + '`').join('\n'));
    }
    return new vscode.MarkdownString(md.join('\n\n'));
  }
}

// ---------------------------------------------------------------------------
// Signature Help
// ---------------------------------------------------------------------------

class XmcppSignatureHelpProvider {
  provideSignatureHelp(document, position) {
    const model = getModel(document);
    const offset = document.offsetAt(position);
    if (inCommentOrString(model, offset)) return null;

    const ctx = scope.findCallContext(model, offset);
    if (!ctx || ctx.calleeIdx < 0) return null;
    const tokens = model.tokens;
    const nameIdx = ctx.calleeIdx;
    const nameTok = tokens[nameIdx];
    if (!nameTok) return null;
    const calleeName = nameTok.text;

    let candidates = [];
    const dotIdx = nameIdx - 1 >= 0 && MEMBER_ACCESSORS.has(tokens[nameIdx - 1].text) ? nameIdx - 1 : -1;

    if (dotIdx >= 0) {
      const recv = scope.receiverTypeBeforeDot(model, dotIdx);
      if (recv && recv.type) {
        if (String(recv.type).startsWith('__namespace__')) {
          const nsName = String(recv.type).slice('__namespace__'.length);
          const target = model.namespaces && model.namespaces.get(nsName);
          const sym = target && target.exports.get(calleeName);
          if (sym) candidates.push(sym);
        } else {
          const members = scope.listTypeMembers(model, recv.type);
          const matched = members.filter((m) => m.name === calleeName);
          for (const m of matched) {
            candidates.push({ name: m.name, params: m.params || [], signature: m.detail, documentation: m.documentation || '', returnType: m.returnType });
          }
          if (!candidates.length) {
            const mr = scope.resolveMemberType(model, recv.type, calleeName, {});
            if (mr) candidates.push({ name: calleeName, params: mr.params || [], signature: mr.signature || mr.detail, documentation: mr.documentation || '', returnType: mr.returnType });
          }
        }
      }
    } else {
      const sym = scope.resolveIdentifier(model, calleeName, nameTok.start);
      if (sym) {
        const list = sym.overloads && sym.overloads.length ? sym.overloads : [sym];
        for (const s of list) candidates.push(s);
      } else if (builtins.TYPE_MAP.has(calleeName)) {
        candidates.push({ name: calleeName, params: [], signature: `${calleeName}(...)`, documentation: '' });
      }
    }

    // 类/结构体构造调用：缩小到构造函数签名
    if (candidates.length === 1) {
      const only = candidates[0];
      const ctorList = only.constructors ||
        (only.data && only.data.constructors) ||
        (only.decl && only.decl.constructors && only.decl.constructors.length ? only.decl.constructors : null);
      if (ctorList && ctorList.length) {
        candidates = ctorList.map((c) => ({
          name: c.name,
          params: c.params || [],
          signature: formatSignature(c),
          documentation: c.documentation || c.doc || only.documentation || '',
          returnType: only.name,
        }));
      } else if (only.decl && (only.decl.kind === 'struct' || only.decl.kind === 'class')) {
        // 无显式构造函数的结构体：聚合初始化字段列表
        const fields = only.decl.fields || [];
        candidates = [{
          name: calleeName,
          params: fields.map((f) => ({ name: f.name, type: f.type })),
          signature: `${calleeName}(${fields.map((f) => `${f.type} ${f.name}`).join(', ')})`,
          documentation: only.documentation || '',
          returnType: only.name,
        }];
      } else if (builtins.TYPE_MAP.has(calleeName)) {
        candidates.push({ name: calleeName, params: [], signature: `${calleeName}(...)`, documentation: '' });
      }
    }

    if (!candidates.length) return null;
    const sigs = [];
    for (const c of candidates) {
      const params = (c.params || []).map((p) => ({
        label: p.variadic ? `...${p.name || 'args'}` : `${p.type || 'unknown'} ${p.name || ''}`.trim(),
        documentation: p.documentation || '',
      }));
      const label = c.signature || c.detail || buildSignatureLabel(c.name || calleeName, c.returnType, params);
      const doc = c.documentation ? new vscode.MarkdownString(c.documentation) : undefined;
      const si = new vscode.SignatureInformation(label, doc);
      si.parameters = params;
      sigs.push(si);
    }
    const help = new vscode.SignatureHelp();
    help.signatures = sigs;
    help.activeSignature = 0;
    const maxIdx = sigs[0].parameters.length ? sigs[0].parameters.length - 1 : 0;
    help.activeParameter = sigs[0].parameters.length ? Math.min(ctx.argIndex, maxIdx) : 0;
    return help;
  }
}

function formatSignature(c) {
  if (c.signature) return c.signature;
  const params = (c.params || []).map((p) => (p.variadic ? `...${p.name || 'args'}` : `${p.type || 'unknown'} ${p.name || ''}`.trim())).join(', ');
  return `${c.name}(${params})`;
}

function buildSignatureLabel(name, returnType, params) {
  const pstr = params.map((p) => p.label).join(', ');
  return returnType && returnType !== name ? `${returnType} ${name}(${pstr})` : `${name}(${pstr})`;
}

// ---------------------------------------------------------------------------
// Definition
// ---------------------------------------------------------------------------

class XmcppDefinitionProvider {
  provideDefinition(document, position) {
    const model = getModel(document);
    const offset = document.offsetAt(position);
    if (inCommentOrString(model, offset)) return null;

    const idx = tokenIndexAt(model, offset);
    if (idx < 0) return null;
    const tk = model.tokens[idx];
    if (tk.kind !== 'ident' && tk.kind !== 'keyword') return null;
    const name = tk.text;

    // 成员：定位到类型成员声明（访问符位于成员名前一个 token）
    const accIdx = idx - 1;
    const namedTokenIdx = accIdx - 1;
    if (namedTokenIdx >= 0 && MEMBER_ACCESSORS.has(model.tokens[accIdx] && model.tokens[accIdx].text)) {
      // 仅当 accIdx 是访问符且 namedTokenIdx 是接收者时才按成员处理
      const recv = scope.receiverTypeBeforeDot(model, accIdx);
      if (recv && recv.type) {
        const base = typeUtils.parseTypeString(recv.type).base;
        const decl = scope.findTypeDeclaration(model, base);
        if (decl) {
          const range = this.findMemberNameRange(decl, name);
          if (range) return this.locationFor(decl, range, document, model);
        }
      }
      return null;
    }

    // 返回类型位置中的类型名（例如函数返回 Foo）：尝试在类型声明中定位
    const sym = scope.resolveIdentifier(model, name, tk.start);
    if (!sym) return null;
    if (sym.decl && sym.decl.nameRange && sym.kind && ['class', 'struct', 'interface', 'enum', 'alias'].includes(sym.kind)) {
      return this.locationFor(sym.decl, sym.decl.nameRange, document, model);
    }
    if (sym.decl && ['function', 'method', 'constructor', 'variable', 'constant'].includes(sym.decl.kind)) {
      const range = sym.decl.nameRange || (sym.decl.range ? { start: sym.decl.range.start, end: sym.decl.range.start + name.length } : null);
      if (range) return this.locationFor(sym.decl, range, document, model);
    }
    if (sym.sig && sym.sig.decl) {
      const d = sym.sig.decl;
      const range = d.nameRange || d.range;
      if (range) return this.locationFor(d, range, document, model);
    }
    if (sym.isLocal) {
      const meta = sym.localsMeta || {};
      const range = sym.range || (meta.declOffset != null && meta.declOffset > 0 ? { start: meta.declOffset, end: meta.declOffset + name.length } : null);
      if (range) {
        return new vscode.Location(document.uri, new vscode.Range(document.positionAt(range.start), document.positionAt(range.end)));
      }
    }
    return null;
  }

  findMemberNameRange(decl, name) {
    for (const arr of [decl.fields, decl.methods, decl.constructors, decl.enumMembers]) {
      for (const m of arr || []) {
        if (m.name === name && m.nameRange) return m.nameRange;
      }
    }
    return null;
  }

  locationFor(decl, range, document, model) {
    const filePath = decl.module && decl.module.path ? decl.module.path : (model.path || '');
    if (!filePath) {
      return new vscode.Location(document.uri, new vscode.Range(document.positionAt(range.start), document.positionAt(range.end)));
    }
    const text = readFileText(filePath);
    if (text == null) {
      return new vscode.Location(document.uri, new vscode.Range(document.positionAt(range.start), document.positionAt(range.end)));
    }
    // 文件与当前文档一致时直接用 document 的位置计算
    const sameFile = getFilePath(document) === filePath;
    const posAt = (off) => {
      if (sameFile) return document.positionAt(off);
      const lineStarts = [0];
      for (let i = 0; i < text.length; i++) if (text[i] === '\n') lineStarts.push(i + 1);
      let lo = 0;
      let hi = lineStarts.length - 1;
      while (lo < hi) {
        const mid = (lo + hi + 1) >> 1;
        if (lineStarts[mid] <= off) lo = mid;
        else hi = mid - 1;
      }
      return new vscode.Position(lo, off - lineStarts[lo]);
    };
    return new vscode.Location(vscode.Uri.file(filePath), new vscode.Range(posAt(range.start), posAt(range.end)));
  }
}

// ---------------------------------------------------------------------------
// 激活 / 停用
// ---------------------------------------------------------------------------

function activate(context) {
  const completionProvider = new XmcppCompletionProvider();
  const hoverProvider = new XmcppHoverProvider();
  const signatureProvider = new XmcppSignatureHelpProvider();
  const definitionProvider = new XmcppDefinitionProvider();

  context.subscriptions.push(
    vscode.languages.registerCompletionItemProvider(XMCPP_SELECTOR, completionProvider, ...TRIGGER_CHARS),
    vscode.languages.registerHoverProvider(XMCPP_SELECTOR, hoverProvider),
    vscode.languages.registerSignatureHelpProvider(XMCPP_SELECTOR, signatureProvider, '(', ','),
    vscode.languages.registerDefinitionProvider(XMCPP_SELECTOR, definitionProvider),
    vscode.workspace.onDidChangeWorkspaceFolders(() => {
      workspaceInstance = null;
      modelCache.clear();
    }),
    vscode.workspace.onDidChangeTextDocument((e) => {
      const keyPrefix = e.document.uri ? e.document.uri.toString() : e.document.fileName;
      for (const k of modelCache.keys()) {
        if (k.startsWith(`${keyPrefix}@`)) modelCache.delete(k);
      }
    })
  );
}

function deactivate() {
  modelCache.clear();
}

module.exports = { activate, deactivate };
