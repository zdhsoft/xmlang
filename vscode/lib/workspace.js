// 工作区/模块加载：解析 import 路径、加载 .xmcpp 文件模型、构建导出符号表与标准库元数据模块。
'use strict';

const fs = require('fs');
const path = require('path');
const { parseFileModel } = require('./parser');
const builtins = require('./builtins');

const K = builtins.K;

// 文件模块缓存：absPath -> { mtimeMs, size, module }
const moduleCache = new Map();

function statKey(filePath) {
  try {
    const st = fs.statSync(filePath);
    return `${st.mtimeMs}:${st.size}`;
  } catch (_) {
    return null;
  }
}

function readText(filePath) {
  try {
    return fs.readFileSync(filePath, 'utf8');
  } catch (_) {
    return null;
  }
}

function formatParams(params) {
  return (params || []).map((p) => {
    if (p.variadic) return `...${p.name || 'args'}`;
    const t = p.type || 'unknown';
    if (!p.name) return t;
    let s = `${t} ${p.name}`;
    if (p.defaultText != null) s += ` = ${p.defaultText}`;
    return s;
  }).join(', ');
}

// async 函数表达式返回 Promise<T>
function effectiveReturn(fd) {
  const ret = fd.returnType || 'void';
  if (fd.async) return `Promise<${ret}>`;
  return ret;
}

function funcSignature(fd) {
  const ret = effectiveReturn(fd);
  const parts = [];
  if (fd.static) parts.push('static');
  if (fd.async) parts.push('async');
  const prefix = parts.length ? parts.join(' ') + ' ' : '';
  let name = fd.name;
  if (fd.typeParams && fd.typeParams.length) {
    name += `<${fd.typeParams.map((p) => p.name).join(', ')}>`;
  }
  let sig = `${prefix}${ret} ${name}(${formatParams(fd.params)})`;
  if (fd.constMethod) sig += ' const';
  return sig;
}

function buildFuncDoc(fd) {
  const bits = [];
  if (fd.doc) bits.push(fd.doc);
  if (fd.operator) bits.push(`运算符重载 \`${fd.operator}\``);
  if (fd.export) bits.push('已导出');
  return bits.join('\n\n');
}

function buildFuncSymbol(fd, module, owner) {
  const ret = effectiveReturn(fd);
  return {
    name: fd.name,
    kind: owner ? (fd.isCtor ? 'constructor' : 'method') : 'function',
    type: ret,
    returnType: ret,
    declaredReturnType: fd.returnType || 'void',
    params: fd.params || [],
    variadic: (fd.params || []).some((p) => p.variadic),
    typeParams: fd.typeParams || [],
    async: !!fd.async,
    static: !!fd.static,
    isCtor: !!fd.isCtor,
    isDtor: !!fd.isDtor,
    operator: fd.operator || null,
    access: fd.access || 'public',
    signature: funcSignature(fd),
    detail: funcSignature(fd),
    documentation: buildFuncDoc(fd),
    decl: fd,
    module,
    owner: owner || null,
    overloads: null,
  };
}

function buildVarSymbol(v, module) {
  const type = v.type || null;
  return {
    name: v.name,
    kind: v.const ? 'constant' : 'variable',
    type: type || 'unknown',
    detail: type ? `${v.const ? 'const ' : ''}${type}` : 'auto',
    documentation: v.doc || '',
    decl: v,
    module,
    isConst: !!v.const,
    isStatic: !!v.static,
    overloads: null,
  };
}

function buildTypeSymbol(t, module) {
  const tp = t.typeParams && t.typeParams.length ? `<${t.typeParams.map((p) => p.name).join(', ')}>` : '';
  const kindLabel = t.kind === 'alias' ? 'type' : t.kind;
  let detail = `${kindLabel} ${t.name}${tp}`;
  let documentation = t.doc || '';
  if (t.kind === 'alias' && t.aliasTarget) {
    detail += ` = ${t.aliasTarget}`;
  }
  if (t.kind === 'enum' && t.enumMembers && t.enumMembers.length) {
    const members = t.enumMembers.map((m) => m.name).join(', ');
    documentation += (documentation ? '\n\n' : '') + `成员: ${members}`;
  }
  return {
    name: t.name,
    kind: t.kind, // class | struct | interface | enum | alias
    type: t.name,
    detail: detail,
    documentation,
    decl: t,
    module,
    overloads: null,
  };
}

// 将内建元数据（builtins.STD_MODULES）的 export 转成统一符号
function buildMetaSymbol(meta, module, owner) {
  const kindMap = {
    [K.FUNCTION]: 'function',
    [K.METHOD]: 'method',
    [K.CLASS]: 'class',
    [K.STRUCT]: 'struct',
    [K.INTERFACE]: 'interface',
    [K.ENUM]: 'enum',
    [K.CONSTRUCTOR]: 'constructor',
  };
  const kind = owner
    ? (meta.name === owner.name && meta.kind === K.METHOD ? 'method' : kindMap[meta.kind] || 'method')
    : (kindMap[meta.kind] || 'function');
  const sym = {
    name: meta.name,
    kind,
    type: meta.returnType || meta.name,
    returnType: meta.returnType || undefined,
    params: meta.params || [],
    variadic: (meta.params || []).some((p) => p.variadic),
    typeParams: [],
    static: !!meta.isStatic,
    isCtor: meta.kind === K.CONSTRUCTOR,
    signature: meta.signature || `${meta.name}(${formatParams(meta.params || [])})`,
    detail: meta.detail || meta.signature || meta.name,
    documentation: meta.documentation || meta.detail || '',
    data: meta,
    module,
    owner: owner || null,
    overloads: null,
  };
  if (meta.kind === K.CLASS || meta.kind === K.STRUCT || meta.kind === K.INTERFACE) {
    sym.members = meta.members || [];
    sym.constructors = meta.constructors || [];
    sym.type = meta.name;
  }
  return sym;
}

function buildStdSyntheticModule(spec) {
  const meta = builtins.getStdModule(spec);
  if (!meta) return null;
  const module = {
    kind: 'builtin',
    spec,
    path: `langlib/${spec.replace(/\./g, '/')}.xmcpp`,
    name: spec,
    meta,
    exports: new Map(),
    visible: new Map(),
    namespaces: new Map(),
    index: { types: new Map(), funcs: new Map(), vars: new Map() },
    imports: [],
    isStd: true,
    synthetic: true,
  };
  for (const ex of meta.exports || []) {
    const sym = buildMetaSymbol(ex, module, null);
    const existing = module.exports.get(ex.name);
    if (existing && existing.kind === 'function' && sym.kind === 'function') {
      existing.overloads = (existing.overloads || [existing]).concat([sym]);
    } else {
      module.exports.set(ex.name, sym);
    }
    module.visible.set(ex.name, module.exports.get(ex.name));
  }
  return module;
}

function indexFileModel(model) {
  const index = { types: new Map(), funcs: new Map(), vars: new Map() };
  for (const [name, t] of model.types) index.types.set(name, t);
  for (const fd of model.functions) {
    if (!index.funcs.has(fd.name)) index.funcs.set(fd.name, []);
    index.funcs.get(fd.name).push(fd);
  }
  for (const v of model.vars) {
    if (!index.vars.has(v.name)) index.vars.set(v.name, []);
    index.vars.get(v.name).push(v);
  }
  return index;
}

function combineOverloads(sym, existing) {
  if (!existing) return sym;
  if (existing.kind === 'function' && sym.kind === 'function') {
    const list = existing.overloads || [existing];
    existing.overloads = list.concat([sym]);
    return existing;
  }
  return sym; // 后声明覆盖
}

/**
 * 构建文件模块对象（不递归解析其 import；递归由 Workspace 完成）。
 */
function buildFileModule(absPath, text, isStd) {
  const model = parseFileModel(text, absPath, { isDef: absPath.endsWith('.def') });
  const index = indexFileModel(model);
  const module = {
    kind: 'file',
    spec: '',
    path: absPath,
    name: path.basename(absPath).replace(/\.(xmcpp|def)$/, ''),
    model,
    index,
    exports: new Map(),
    visible: new Map(),
    namespaces: new Map(),
    imports: [],
    isStd: !!isStd,
    synthetic: false,
  };
  // 把模块级视图挂到 FileModel 上，scope.js 直接以 FileModel 为上下文
  model.visible = module.visible;
  model.namespaces = module.namespaces;
  model.importBindings = module.imports;
  model.module = module;

  // 本地可见符号
  const localSymbols = new Map();
  for (const [name, t] of index.types) {
    localSymbols.set(name, buildTypeSymbol(t, module));
  }
  for (const [name, fds] of index.funcs) {
    let combined = null;
    for (const fd of fds) {
      const sym = buildFuncSymbol(fd, module, null);
      if (!combined) combined = sym;
      else if (!combined.overloads) combined.overloads = [combined, sym];
      else combined.overloads.push(sym);
    }
    localSymbols.set(name, combined);
  }
  for (const [name, vars] of index.vars) {
    localSymbols.set(name, buildVarSymbol(vars[0], module));
  }
  module.localSymbols = localSymbols;
  model.localSymbols = localSymbols;
  model.exports = module.exports;

  // 导出：声明本身带 export 的
  for (const [name, t] of index.types) {
    if (t.export) module.exports.set(name, localSymbols.get(name));
  }
  for (const [name, fds] of index.funcs) {
    if (fds.some((fd) => fd.export)) module.exports.set(name, localSymbols.get(name));
  }
  for (const [name, vars] of index.vars) {
    if (vars.some((v) => v.export)) module.exports.set(name, localSymbols.get(name));
  }
  return module;
}

/**
 * 解析 export { a, b as c }; 形式的导出（依赖 imports 已解析后的 visible）。
 */
function applyExportList(module) {
  if (!module.model || !module.model.exportList) return;
  for (const item of module.model.exportList) {
    const sym = module.localSymbols.get(item.local) || module.visible.get(item.local);
    if (!sym) continue;
    const existing = module.exports.get(item.exported);
    if (existing && existing !== sym) {
      module.exports.set(item.exported, sym);
    } else {
      module.exports.set(item.exported, sym);
    }
  }
}

// 合并标准库元数据文档到解析得到的符号上，提供更好的悬停说明
function enrichStdSymbols(module, spec) {
  const meta = builtins.getStdModule(spec);
  if (!meta) return module;
  const metaByName = new Map();
  for (const ex of meta.exports || []) metaByName.set(ex.name, ex);
  for (const [name, sym] of module.exports) {
    const m = metaByName.get(name);
    if (!m) continue;
    if (!sym.documentation && m.documentation) sym.documentation = m.documentation;
    if (m.detail && (!sym.detail || sym.detail === sym.name)) sym.detail = m.detail;
    if (sym.decl && (sym.kind === 'class' || sym.kind === 'struct')) {
      const members = new Map((m.members || []).map((x) => [x.name, x]));
      for (const f of sym.decl.fields || []) {
        const mm = members.get(f.name);
        if (mm && !f.doc) f.doc = mm.documentation || '';
      }
      for (const fn of sym.decl.methods || []) {
        const mm = members.get(fn.name);
        if (mm) {
          if (!fn.doc) fn.doc = mm.documentation || '';
        }
      }
      for (const c of sym.decl.constructors || []) {
        if (!c.doc && m.documentation) c.doc = m.documentation;
      }
    }
  }
  return module;
}

// ---------------------------------------------------------------------------
// Workspace：按文档所在目录与工作区根解析模块，并维护跨文档缓存
// ---------------------------------------------------------------------------

class Workspace {
  constructor(workspaceRoots) {
    this.roots = (workspaceRoots || []).filter(Boolean);
    this.langlibCache = new Map(); // startDir -> langlib root or null
    this.loading = new Set();
  }

  findLanglibRoot(fromFile) {
    const starts = [];
    if (fromFile) starts.push(path.dirname(fromFile));
    for (const r of this.roots) starts.push(r);
    const seen = new Set();
    for (let start of starts) {
      let dir = path.resolve(start);
      if (this.langlibCache.has(dir)) {
        const hit = this.langlibCache.get(dir);
        if (hit) return hit;
        continue;
      }
      const visited = [];
      let found = null;
      for (let i = 0; i < 10 && dir; i++) {
        visited.push(dir);
        try {
          if (fs.existsSync(path.join(dir, 'langlib', 'std')) && fs.statSync(path.join(dir, 'langlib', 'std')).isDirectory()) {
            found = path.join(dir, 'langlib');
            break;
          }
        } catch (_) { /* ignore */ }
        const parent = path.dirname(dir);
        if (parent === dir) break;
        dir = parent;
      }
      for (const v of visited) {
        if (seen.has(v)) continue;
        seen.add(v);
        this.langlibCache.set(v, found);
      }
      if (found) return found;
    }
    return null;
  }

  resolveSpec(spec, fromFile) {
    if (!spec) return null;
    const clean = spec.trim();
    if (!clean) return null;
    // 相对路径
    if (clean.startsWith('./') || clean.startsWith('../')) {
      const base = fromFile ? path.dirname(fromFile) : (this.roots[0] || process.cwd());
      let p = path.resolve(base, clean);
      if (!path.extname(p)) p += '.xmcpp';
      return { path: p, isStd: false, exists: fs.existsSync(p) };
    }
    // 标准库
    if (clean.startsWith('std.') || clean === 'std') {
      const rel = clean.replace(/\./g, '/') + '.xmcpp';
      const langlib = this.findLanglibRoot(fromFile);
      if (langlib) {
        const p = path.join(langlib, rel);
        if (fs.existsSync(p)) return { path: p, isStd: true, exists: true };
      }
      return { path: null, spec: clean, isStd: true, exists: !!builtins.getStdModule(clean) };
    }
    // lib/ 前缀
    const dirs = [];
    if (clean.startsWith('lib/')) {
      for (const r of this.roots) dirs.push(r);
      dirs.push(fromFile ? path.dirname(fromFile) : (this.roots[0] || process.cwd()));
    } else {
      if (fromFile) dirs.push(path.dirname(fromFile));
      for (const r of this.roots) {
        dirs.push(path.join(r, 'lib'));
        dirs.push(r);
      }
      const langlib = this.findLanglibRoot(fromFile);
      if (langlib) dirs.push(langlib);
    }
    const namePath = clean.replace(/\./g, '/');
    const exts = path.extname(clean) ? [''] : ['.xmcpp'];
    for (const d of dirs) {
      for (const ext of exts) {
        const cands = [
          path.join(d, clean + ext),
          path.join(d, namePath + ext),
          path.join(d, clean, 'index.xmcpp'),
        ];
        for (const c of cands) {
          if (fs.existsSync(c) && fs.statSync(c).isFile()) {
            return { path: c, isStd: false, exists: true };
          }
        }
      }
    }
    return { path: null, spec: clean, isStd: false, exists: false };
  }

  loadDependency(absPath, isStd) {
    if (!absPath) return null;
    if (this.loading.has(absPath)) return null;
    const key = statKey(absPath);
    if (key == null) return null;
    const cached = moduleCache.get(absPath);
    if (cached && cached.statKey === key) return cached.module;
    const text = readText(absPath);
    if (text == null) return null;
    const module = buildFileModule(absPath, text, isStd);
    this.resolveModuleImports(module);
    moduleCache.set(absPath, { statKey: key, module });
    return module;
  }

  loadStdSynthetic(spec) {
    const mod = buildStdSyntheticModule(spec);
    if (mod) {
      moduleCache.set(`builtin:${spec}`, { statKey: 'builtin', module: mod });
    }
    return mod;
  }

  getStdModule(spec, fromFile) {
    const resolved = this.resolveSpec(spec, fromFile);
    if (resolved && resolved.path) {
      const fileMod = this.loadDependency(resolved.path, true);
      if (fileMod) {
        fileMod.spec = spec;
        enrichStdSymbols(fileMod, spec);
        return fileMod;
      }
    }
    const cached = moduleCache.get(`builtin:${spec}`);
    if (cached) return cached.module;
    const mod = buildStdSyntheticModule(spec);
    if (mod) moduleCache.set(`builtin:${spec}`, { statKey: 'builtin', module: mod });
    return mod;
  }

  resolveOneImport(imp, fromFile) {
    const spec = imp.path;
    if (!spec) return null;
    if (spec.startsWith('std.') || spec === 'std') {
      return this.getStdModule(spec, fromFile);
    }
    const resolved = this.resolveSpec(spec, fromFile);
    if (resolved && resolved.exists) {
      return this.loadDependency(resolved.path, resolved.isStd);
    }
    // 找不到文件且没有元数据：返回占位模块，避免上层崩溃
    return null;
  }

  /**
   * 解析模块的 imports，并建立 visible / namespaces 表。
   */
  resolveModuleImports(module) {
    if (!module || module.synthetic || module.importsResolved) return;
    module.importsResolved = true;
    if (this.loading.has(module.path)) return;
    this.loading.add(module.path);
    try {
      for (const imp of module.model.imports || []) {
        const target = this.resolveOneImport(imp, module.path);
        const binding = { decl: imp, module: target };
        module.imports.push(binding);
        if (!target) continue;
        if (imp.selective && imp.selective.length) {
          for (const item of imp.selective) {
            const sym = target.exports.get(item.name) || target.visible.get(item.name);
            const localName = item.alias || item.name;
            if (sym) {
              module.visible.set(localName, sym);
            } else {
              module.visible.set(localName, {
                name: localName,
                kind: 'variable',
                type: 'unknown',
                detail: `imported from ${imp.path}`,
                documentation: `来自模块 \`${imp.path}\` 的导入符号（未解析到定义）。`,
                module: target,
                unresolved: true,
              });
            }
          }
        } else if (imp.alias) {
          module.namespaces.set(imp.alias, target);
        } else {
          // 普通 import：导出符号直接可见
          for (const [name, sym] of target.exports) {
            module.visible.set(name, sym);
          }
        }
      }
      applyExportList(module);
      // 注册 std 模块路径命名空间：`std.io.` 与导入别名均可补全成员
      this.registerStdNamespaces(module);
    } finally {
      this.loading.delete(module.path);
    }
  }

  // 让 `std.io.` 这类限定访问可补全（使用元数据合成命名空间，避免递归加载文件）
  registerStdNamespaces(module) {
    const stdPseudo = {
      kind: 'builtin',
      spec: 'std',
      name: 'std',
      path: '',
      meta: { detail: '标准库命名空间', documentation: '标准库模块集合，可用 `std.<模块>.<符号>` 访问。' },
      exports: new Map(),
      visible: new Map(),
      namespaces: new Map(),
      index: { types: new Map(), funcs: new Map(), vars: new Map() },
      imports: [],
      isStd: true,
      synthetic: true,
    };
    for (const meta of builtins.listStdModules()) {
      const spec = meta.name; // 例如 std.io
      const sub = spec.split('.').slice(1); // ['io']，std 本身即 stdPseudo
      if (!sub.length) continue;
      let cur = stdPseudo;
      let curSpec = 'std';
      for (let k = 0; k < sub.length; k++) {
        const seg = sub[k];
        const isLeaf = k === sub.length - 1;
        const fullSpec = curSpec + '.' + seg;
        if (!cur.namespaces.has(seg)) {
          const mod = buildStdSyntheticModule(fullSpec) || {
            kind: 'builtin', spec: fullSpec, name: seg, path: '',
            meta: { detail: fullSpec, documentation: '' }, exports: new Map(), visible: new Map(),
            namespaces: new Map(), index: { types: new Map(), funcs: new Map(), vars: new Map() },
            imports: [], isStd: true, synthetic: true,
          };
          cur.namespaces.set(seg, mod);
          module.namespaces.set(fullSpec, mod);
          cur.exports.set(seg, {
            name: seg, kind: 'module', type: `__namespace__${fullSpec}`,
            detail: isLeaf ? `标准库模块 ${fullSpec}` : `标准库命名空间 ${fullSpec}`,
            documentation: (isLeaf && meta.documentation) || (mod.meta && mod.meta.documentation) || '',
          });
        }
        cur = cur.namespaces.get(seg);
        curSpec = fullSpec;
        if (isLeaf) break;
      }
    }
    if (stdPseudo.namespaces.size > 0) {
      module.namespaces.set('std', stdPseudo);
    }
  }

  /**
   * 为当前文档建立模块对象并解析其导入。
   */
  moduleForDocument(text, filePath) {
    const module = buildFileModule(filePath || '', text || '', false);
    this.resolveModuleImports(module);
    return module.model;
  }
}

module.exports = {
  Workspace,
  buildMetaSymbol,
  buildStdSyntheticModule,
  formatParams,
  effectiveReturn,
  funcSignature,
  buildFuncSymbol,
  buildVarSymbol,
  buildTypeSymbol,
};
