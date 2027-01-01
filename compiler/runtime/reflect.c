/* Runtime reflection objects and metadata tables. Included from runtime.c. */

/* Fiber yield is implemented in fiber.c. */

typedef struct XmReflectTypeMeta XmReflectTypeMeta;
typedef struct XmReflectFieldMeta XmReflectFieldMeta;
typedef struct XmReflectMethodMeta XmReflectMethodMeta;
typedef struct XmReflectMemberMeta XmReflectMemberMeta;
typedef struct XmReflectTag XmReflectTag;

struct XmReflectTag {
    char *key;
    char *value;
};

struct XmReflectFieldMeta {
    char *name;
    int64_t type_id;
    int64_t offset;
    int64_t size;
    int64_t is_ref;
    XmReflectTag *tags;
    int64_t tag_count;
};

struct XmReflectMethodMeta {
    char *name;
    int64_t method_id;
    void *thunk;
};

struct XmReflectMemberMeta {
    char *name;
    int64_t value;
};

struct XmReflectTypeMeta {
    int64_t type_id;
    char *name;
    int64_t kind;
    XmReflectFieldMeta *fields;
    int64_t field_count;
    XmReflectMethodMeta *methods;
    int64_t method_count;
    XmReflectMemberMeta *members;
    int64_t member_count;
    char **decorators;
    int64_t decorator_count;
    void *typeinfo;
    int64_t alloc_size;
};

typedef struct XmReflectType {
    XmHeader h;
    int64_t type_id;
    XmString *name;
    void *target; /* boxed unknown of the reflected value, or NULL */
} XmReflectType;

typedef struct XmReflectField {
    XmHeader h;
    int64_t type_id;
    int64_t index;
    void *target;
} XmReflectField;

typedef struct XmReflectMethod {
    XmHeader h;
    int64_t type_id;
    int64_t index;
    void *target;
} XmReflectMethod;

typedef struct XmReflectMember {
    XmHeader h;
    int64_t type_id;
    int64_t index;
} XmReflectMember;

static XmTypeInfo xm_ti_rtype = {"TypeInfo", 40, XM_KIND_RUNTIME, -1, NULL, 0, NULL, NULL, 0};
static XmTypeInfo xm_ti_rfield = {"FieldInfo", 41, XM_KIND_RUNTIME, -1, NULL, 0, NULL, NULL, 0};
static XmTypeInfo xm_ti_rmethod = {"MethodInfo", 42, XM_KIND_RUNTIME, -1, NULL, 0, NULL, NULL, 0};
static XmTypeInfo xm_ti_rmember = {"MemberInfo", 43, XM_KIND_RUNTIME, -1, NULL, 0, NULL, NULL, 0};

static XmReflectTypeMeta *xm_rmeta = NULL;
static int64_t xm_rmeta_len = 0;
static int64_t xm_rmeta_cap = 0;

static char *xm_dup_cstr(const char *s) {
    if (!s) s = "";
    size_t n = strlen(s);
    char *p = (char *)malloc(n + 1);
    if (!p) xm_fatal("out of memory");
    memcpy(p, s, n + 1);
    return p;
}

static XmReflectTypeMeta *xm_rmeta_get(int64_t type_id, int create) {
    for (int64_t i = 0; i < xm_rmeta_len; i++) {
        if (xm_rmeta[i].type_id == type_id) return &xm_rmeta[i];
    }
    if (!create) return NULL;
    if (xm_rmeta_len >= xm_rmeta_cap) {
        int64_t ncap = xm_rmeta_cap ? xm_rmeta_cap * 2 : 16;
        XmReflectTypeMeta *n = (XmReflectTypeMeta *)realloc(xm_rmeta, (size_t)ncap * sizeof(XmReflectTypeMeta));
        if (!n) xm_fatal("out of memory");
        xm_rmeta = n;
        xm_rmeta_cap = ncap;
    }
    XmReflectTypeMeta *m = &xm_rmeta[xm_rmeta_len++];
    memset(m, 0, sizeof(*m));
    m->type_id = type_id;
    m->name = xm_dup_cstr("");
    m->kind = XM_KIND_BUILTIN;
    return m;
}

static void xm_rtype_dtor(void *p) {
    XmReflectType *o = (XmReflectType *)p;
    if (o->name) xm_release(o->name);
    if (o->target) xm_release(o->target);
    o->name = NULL;
    o->target = NULL;
}

static void xm_rfield_dtor(void *p) {
    XmReflectField *o = (XmReflectField *)p;
    if (o->target) xm_release(o->target);
    o->target = NULL;
}

static void xm_rmethod_dtor(void *p) {
    XmReflectMethod *o = (XmReflectMethod *)p;
    if (o->target) xm_release(o->target);
    o->target = NULL;
}

static void xm_reflect_init_tis(void) {
    if (!xm_ti_rtype.dtor) {
        xm_ti_rtype.dtor = xm_rtype_dtor;
        xm_ti_rfield.dtor = xm_rfield_dtor;
        xm_ti_rmethod.dtor = xm_rmethod_dtor;
    }
}

static void *xm_reflect_unwrap(void *recv) {
    if (!recv) return NULL;
    XmHeader *h = (XmHeader *)recv;
    if (h->ti == &xm_ti_box) {
        XmBox *b = (XmBox *)recv;
        if (b->is_ref) return b->obj;
        return recv;
    }
    return recv;
}

static int xm_is_rtype(void *p) {
    return p && ((XmHeader *)p)->ti == &xm_ti_rtype;
}
static int xm_is_rfield(void *p) {
    return p && ((XmHeader *)p)->ti == &xm_ti_rfield;
}
static int xm_is_rmethod(void *p) {
    return p && ((XmHeader *)p)->ti == &xm_ti_rmethod;
}
static int xm_is_rmember(void *p) {
    return p && ((XmHeader *)p)->ti == &xm_ti_rmember;
}

static XmReflectType *xm_rtype_new(int64_t type_id, XmString *name, void *target) {
    xm_reflect_init_tis();
    XmReflectType *o = (XmReflectType *)xm_alloc((int64_t)sizeof(XmReflectType), &xm_ti_rtype);
    o->type_id = type_id;
    if (name) {
        xm_retain(name);
        o->name = name;
    } else {
        XmReflectTypeMeta *m = xm_rmeta_get(type_id, 0);
        o->name = xm_str_cstr(m && m->name ? m->name : "");
    }
    o->target = target;
    if (target) xm_retain(target);
    return o;
}

static XmReflectField *xm_rfield_new(int64_t type_id, int64_t index, void *target) {
    xm_reflect_init_tis();
    XmReflectField *o = (XmReflectField *)xm_alloc((int64_t)sizeof(XmReflectField), &xm_ti_rfield);
    o->type_id = type_id;
    o->index = index;
    o->target = target;
    if (target) xm_retain(target);
    return o;
}

static XmReflectMethod *xm_rmethod_new(int64_t type_id, int64_t index, void *target) {
    xm_reflect_init_tis();
    XmReflectMethod *o = (XmReflectMethod *)xm_alloc((int64_t)sizeof(XmReflectMethod), &xm_ti_rmethod);
    o->type_id = type_id;
    o->index = index;
    o->target = target;
    if (target) xm_retain(target);
    return o;
}

static XmReflectMember *xm_rmember_new(int64_t type_id, int64_t index) {
    xm_reflect_init_tis();
    XmReflectMember *o = (XmReflectMember *)xm_alloc((int64_t)sizeof(XmReflectMember), &xm_ti_rmember);
    o->type_id = type_id;
    o->index = index;
    return o;
}

static void *xm_box_obj_unknown(void *obj) {
    return xm_box_ref(XM_TYPE_UNKNOWN, obj);
}

void xm_reflect_register_type(int64_t type_id, const char *name, int64_t kind) {
    XmReflectTypeMeta *m = xm_rmeta_get(type_id, 1);
    free(m->name);
    m->name = xm_dup_cstr(name);
    m->kind = kind;
}

void xm_reflect_register_field(int64_t type_id, const char *name, int64_t field_tid, int64_t offset, int64_t size, int64_t is_ref) {
    XmReflectTypeMeta *m = xm_rmeta_get(type_id, 1);
    m->fields = (XmReflectFieldMeta *)realloc(m->fields, (size_t)(m->field_count + 1) * sizeof(XmReflectFieldMeta));
    if (!m->fields) xm_fatal("out of memory");
    XmReflectFieldMeta *f = &m->fields[m->field_count++];
    memset(f, 0, sizeof(*f));
    f->name = xm_dup_cstr(name);
    f->type_id = field_tid;
    f->offset = offset;
    f->size = size > 0 ? size : 8;
    f->is_ref = is_ref;
}

void xm_reflect_register_field_tag(int64_t type_id, const char *field, const char *key, const char *value) {
    XmReflectTypeMeta *m = xm_rmeta_get(type_id, 0);
    if (!m) return;
    for (int64_t i = 0; i < m->field_count; i++) {
        if (strcmp(m->fields[i].name, field) == 0) {
            XmReflectFieldMeta *f = &m->fields[i];
            f->tags = (XmReflectTag *)realloc(f->tags, (size_t)(f->tag_count + 1) * sizeof(XmReflectTag));
            if (!f->tags) xm_fatal("out of memory");
            f->tags[f->tag_count].key = xm_dup_cstr(key);
            f->tags[f->tag_count].value = xm_dup_cstr(value);
            f->tag_count++;
            return;
        }
    }
}

void xm_reflect_register_method(int64_t type_id, const char *name, int64_t method_id, void *thunk) {
    XmReflectTypeMeta *m = xm_rmeta_get(type_id, 1);
    m->methods = (XmReflectMethodMeta *)realloc(m->methods, (size_t)(m->method_count + 1) * sizeof(XmReflectMethodMeta));
    if (!m->methods) xm_fatal("out of memory");
    XmReflectMethodMeta *x = &m->methods[m->method_count++];
    x->name = xm_dup_cstr(name);
    x->method_id = method_id;
    x->thunk = thunk;
}

void xm_reflect_register_decorator(int64_t type_id, const char *name) {
    XmReflectTypeMeta *m = xm_rmeta_get(type_id, 1);
    m->decorators = (char **)realloc(m->decorators, (size_t)(m->decorator_count + 1) * sizeof(char *));
    if (!m->decorators) xm_fatal("out of memory");
    m->decorators[m->decorator_count++] = xm_dup_cstr(name);
}

void xm_reflect_register_member(int64_t type_id, const char *name, int64_t value) {
    XmReflectTypeMeta *m = xm_rmeta_get(type_id, 1);
    m->members = (XmReflectMemberMeta *)realloc(m->members, (size_t)(m->member_count + 1) * sizeof(XmReflectMemberMeta));
    if (!m->members) xm_fatal("out of memory");
    XmReflectMemberMeta *x = &m->members[m->member_count++];
    x->name = xm_dup_cstr(name);
    x->value = value;
}

void *xm_reflect_type(int64_t type_id, XmString *name) {
    return xm_rtype_new(type_id, name, NULL);
}

void *xm_reflect_value(void *box, XmString *name) {
    int64_t tid = XM_TYPE_UNKNOWN;
    if (box) {
        XmBox *b = (XmBox *)box;
        tid = b->type_id;
        if (b->is_ref && b->obj) {
            XmTypeInfo *ti = xm_ti_of(b->obj);
            if (ti) tid = ti->type_id;
        }
    }
    return xm_rtype_new(tid, name, box);
}

static int64_t xm_reflect_tid_of(void *obj) {
    if (xm_is_rtype(obj)) return ((XmReflectType *)obj)->type_id;
    if (xm_is_rfield(obj)) return ((XmReflectField *)obj)->type_id;
    if (xm_is_rmethod(obj)) return ((XmReflectMethod *)obj)->type_id;
    if (xm_is_rmember(obj)) return ((XmReflectMember *)obj)->type_id;
    return 0;
}

XmString *xm_reflect_name(void *recv) {
    void *obj = xm_reflect_unwrap(recv);
    if (xm_is_rtype(obj)) {
        XmReflectType *t = (XmReflectType *)obj;
        if (t->name) {
            xm_retain(t->name);
            return t->name;
        }
    }
    if (xm_is_rfield(obj)) {
        XmReflectField *f = (XmReflectField *)obj;
        XmReflectTypeMeta *m = xm_rmeta_get(f->type_id, 0);
        if (m && f->index >= 0 && f->index < m->field_count) return xm_str_cstr(m->fields[f->index].name);
    }
    if (xm_is_rmethod(obj)) {
        XmReflectMethod *f = (XmReflectMethod *)obj;
        XmReflectTypeMeta *m = xm_rmeta_get(f->type_id, 0);
        if (m && f->index >= 0 && f->index < m->method_count) return xm_str_cstr(m->methods[f->index].name);
    }
    if (xm_is_rmember(obj)) {
        XmReflectMember *f = (XmReflectMember *)obj;
        XmReflectTypeMeta *m = xm_rmeta_get(f->type_id, 0);
        if (m && f->index >= 0 && f->index < m->member_count) return xm_str_cstr(m->members[f->index].name);
    }
    int64_t tid = xm_reflect_tid_of(obj);
    XmReflectTypeMeta *m = xm_rmeta_get(tid, 0);
    return xm_str_cstr(m && m->name ? m->name : "");
}

XmString *xm_reflect_kind(void *recv) {
    void *obj = xm_reflect_unwrap(recv);
    int64_t tid = xm_reflect_tid_of(obj);
    XmReflectTypeMeta *m = xm_rmeta_get(tid, 0);
    int64_t k = m ? m->kind : XM_KIND_BUILTIN;
    switch (k) {
        case XM_KIND_CLASS: return xm_str_cstr("class");
        case XM_KIND_STRUCT: return xm_str_cstr("struct");
        case XM_KIND_INTERFACE: return xm_str_cstr("interface");
        case XM_KIND_ENUM: return xm_str_cstr("enum");
        default: return xm_str_cstr("builtin");
    }
}

int64_t xm_reflect_is_struct(void *recv) {
    void *obj = xm_reflect_unwrap(recv);
    XmReflectTypeMeta *m = xm_rmeta_get(xm_reflect_tid_of(obj), 0);
    return m && m->kind == XM_KIND_STRUCT ? 1 : 0;
}
int64_t xm_reflect_is_class(void *recv) {
    void *obj = xm_reflect_unwrap(recv);
    XmReflectTypeMeta *m = xm_rmeta_get(xm_reflect_tid_of(obj), 0);
    return m && m->kind == XM_KIND_CLASS ? 1 : 0;
}
int64_t xm_reflect_is_enum(void *recv) {
    void *obj = xm_reflect_unwrap(recv);
    XmReflectTypeMeta *m = xm_rmeta_get(xm_reflect_tid_of(obj), 0);
    return m && m->kind == XM_KIND_ENUM ? 1 : 0;
}

int64_t xm_reflect_field_count(void *recv) {
    void *obj = xm_reflect_unwrap(recv);
    XmReflectTypeMeta *m = xm_rmeta_get(xm_reflect_tid_of(obj), 0);
    return m ? m->field_count : 0;
}

XmVector *xm_reflect_fields(void *recv) {
    void *obj = xm_reflect_unwrap(recv);
    XmVector *v = xm_vec_new(8, 1);
    if (!xm_is_rtype(obj)) return v;
    XmReflectType *t = (XmReflectType *)obj;
    XmReflectTypeMeta *m = xm_rmeta_get(t->type_id, 0);
    if (!m) return v;
    for (int64_t i = 0; i < m->field_count; i++) {
        XmReflectField *f = xm_rfield_new(t->type_id, i, t->target);
        void *box = xm_box_obj_unknown(f);
        xm_vec_push(v, &box);
        xm_release(box);
        xm_release(f);
    }
    return v;
}

void *xm_reflect_field(void *recv, XmString *name) {
    void *obj = xm_reflect_unwrap(recv);
    if (!xm_is_rtype(obj) || !name) return xm_box_obj_unknown(NULL);
    XmReflectType *t = (XmReflectType *)obj;
    XmReflectTypeMeta *m = xm_rmeta_get(t->type_id, 0);
    if (!m) return xm_box_obj_unknown(NULL);
    for (int64_t i = 0; i < m->field_count; i++) {
        if (name->data && strcmp(m->fields[i].name, name->data) == 0) {
            XmReflectField *f = xm_rfield_new(t->type_id, i, t->target);
            void *box = xm_box_obj_unknown(f);
            xm_release(f);
            return box;
        }
    }
    return xm_box_obj_unknown(NULL);
}

void *xm_reflect_method(void *recv, XmString *name) {
    void *obj = xm_reflect_unwrap(recv);
    if (!xm_is_rtype(obj) || !name) return xm_box_obj_unknown(NULL);
    XmReflectType *t = (XmReflectType *)obj;
    XmReflectTypeMeta *m = xm_rmeta_get(t->type_id, 0);
    if (!m) return xm_box_obj_unknown(NULL);
    for (int64_t i = 0; i < m->method_count; i++) {
        if (name->data && strcmp(m->methods[i].name, name->data) == 0) {
            XmReflectMethod *f = xm_rmethod_new(t->type_id, i, t->target);
            void *box = xm_box_obj_unknown(f);
            xm_release(f);
            return box;
        }
    }
    return xm_box_obj_unknown(NULL);
}

void xm_reflect_register_layout(int64_t type_id, void *typeinfo, int64_t alloc_size) {
    XmReflectTypeMeta *m = xm_rmeta_get(type_id, 1);
    m->typeinfo = typeinfo;
    m->alloc_size = alloc_size;
}

void *xm_reflect_create(void *recv) {
    void *obj = xm_reflect_unwrap(recv);
    int64_t tid = xm_reflect_tid_of(obj);
    XmReflectTypeMeta *m = xm_rmeta_get(tid, 0);
    if (!m || !m->typeinfo) return xm_box_obj_unknown(NULL);
    int64_t sz = m->alloc_size > 0 ? m->alloc_size : 16;
    void *inst = xm_alloc(sz, (XmTypeInfo *)m->typeinfo);
    void *box = xm_box_ref(tid, inst);
    xm_release(inst);
    return box;
}

XmVector *xm_reflect_methods(void *recv) {
    void *obj = xm_reflect_unwrap(recv);
    XmVector *v = xm_vec_new(8, 1);
    if (!xm_is_rtype(obj)) return v;
    XmReflectType *t = (XmReflectType *)obj;
    XmReflectTypeMeta *m = xm_rmeta_get(t->type_id, 0);
    if (!m) return v;
    for (int64_t i = 0; i < m->method_count; i++) {
        XmReflectMethod *f = xm_rmethod_new(t->type_id, i, t->target);
        void *box = xm_box_obj_unknown(f);
        xm_vec_push(v, &box);
        xm_release(box);
        xm_release(f);
    }
    return v;
}

XmVector *xm_reflect_members(void *recv) {
    void *obj = xm_reflect_unwrap(recv);
    XmVector *v = xm_vec_new(8, 1);
    int64_t tid = xm_reflect_tid_of(obj);
    XmReflectTypeMeta *m = xm_rmeta_get(tid, 0);
    if (!m) return v;
    for (int64_t i = 0; i < m->member_count; i++) {
        XmReflectMember *f = xm_rmember_new(tid, i);
        void *box = xm_box_obj_unknown(f);
        xm_vec_push(v, &box);
        xm_release(box);
        xm_release(f);
    }
    return v;
}

int64_t xm_reflect_has_decorator(void *recv, XmString *name) {
    void *obj = xm_reflect_unwrap(recv);
    XmReflectTypeMeta *m = xm_rmeta_get(xm_reflect_tid_of(obj), 0);
    if (!m || !name || !name->data) return 0;
    for (int64_t i = 0; i < m->decorator_count; i++) {
        if (strcmp(m->decorators[i], name->data) == 0) return 1;
    }
    return 0;
}

XmString *xm_reflect_field_name(void *recv) { return xm_reflect_name(recv); }

void *xm_reflect_field_type(void *recv) {
    void *obj = xm_reflect_unwrap(recv);
    if (!xm_is_rfield(obj)) return xm_box_obj_unknown(NULL);
    XmReflectField *f = (XmReflectField *)obj;
    XmReflectTypeMeta *m = xm_rmeta_get(f->type_id, 0);
    int64_t ftid = 0;
    const char *nm = "";
    if (m && f->index >= 0 && f->index < m->field_count) {
        ftid = m->fields[f->index].type_id;
        XmReflectTypeMeta *fm = xm_rmeta_get(ftid, 0);
        if (fm && fm->name) nm = fm->name;
    }
    XmReflectType *t = xm_rtype_new(ftid, xm_str_cstr(nm), NULL);
    void *box = xm_box_obj_unknown(t);
    xm_release(t);
    return box;
}

static void *xm_target_obj(void *target_box) {
    if (!target_box) return NULL;
    XmBox *b = (XmBox *)target_box;
    if (((XmHeader *)target_box)->ti == &xm_ti_box) {
        if (b->is_ref) return b->obj;
        return NULL;
    }
    return target_box;
}

static void *xm_box_load_field(void *base, XmReflectFieldMeta *fm) {
    if (!base || !fm) return xm_box_i64(XM_TYPE_NIL, 0);
    char *addr = (char *)base + fm->offset;
    if (fm->is_ref) {
        void *p = *(void **)addr;
        return xm_box_ref(fm->type_id, p);
    }
    if (fm->type_id == XM_TYPE_F64) {
        double v = 0;
        memcpy(&v, addr, sizeof(double));
        return xm_box_f64(XM_TYPE_F64, v);
    }
    if (fm->type_id == XM_TYPE_BOOL) {
        return xm_box_i64(XM_TYPE_BOOL, (*(unsigned char *)addr) ? 1 : 0);
    }
    int64_t v = 0;
    if (fm->size == 1) v = *(int8_t *)addr;
    else if (fm->size == 2) v = *(int16_t *)addr;
    else if (fm->size == 4) v = *(int32_t *)addr;
    else memcpy(&v, addr, fm->size > 8 ? 8 : (size_t)fm->size);
    return xm_box_i64(fm->type_id, v);
}

static void xm_box_store_field(void *base, XmReflectFieldMeta *fm, void *box) {
    if (!base || !fm || !box) return;
    char *addr = (char *)base + fm->offset;
    XmBox *b = (XmBox *)box;
    if (fm->is_ref) {
        void *old = *(void **)addr;
        void *nv = b->is_ref ? b->obj : NULL;
        if (nv) xm_retain(nv);
        *(void **)addr = nv;
        if (old) xm_release(old);
        return;
    }
    if (fm->type_id == XM_TYPE_F64) {
        double v = b->f;
        memcpy(addr, &v, sizeof(double));
        return;
    }
    if (fm->type_id == XM_TYPE_BOOL) {
        *(unsigned char *)addr = b->i ? 1 : 0;
        return;
    }
    int64_t v = b->i;
    if (fm->size == 1) *(int8_t *)addr = (int8_t)v;
    else if (fm->size == 2) *(int16_t *)addr = (int16_t)v;
    else if (fm->size == 4) *(int32_t *)addr = (int32_t)v;
    else memcpy(addr, &v, fm->size > 8 ? 8 : (size_t)fm->size);
}

void *xm_reflect_field_get(void *recv) {
    void *obj = xm_reflect_unwrap(recv);
    if (!xm_is_rfield(obj)) return xm_box_i64(XM_TYPE_NIL, 0);
    XmReflectField *f = (XmReflectField *)obj;
    XmReflectTypeMeta *m = xm_rmeta_get(f->type_id, 0);
    if (!m || f->index < 0 || f->index >= m->field_count) return xm_box_i64(XM_TYPE_NIL, 0);
    void *base = xm_target_obj(f->target);
    return xm_box_load_field(base, &m->fields[f->index]);
}

void xm_reflect_field_set(void *recv, void *box) {
    void *obj = xm_reflect_unwrap(recv);
    if (!xm_is_rfield(obj)) return;
    XmReflectField *f = (XmReflectField *)obj;
    XmReflectTypeMeta *m = xm_rmeta_get(f->type_id, 0);
    if (!m || f->index < 0 || f->index >= m->field_count) return;
    void *base = xm_target_obj(f->target);
    xm_box_store_field(base, &m->fields[f->index], box);
}

XmString *xm_reflect_field_tag(void *recv, XmString *key) {
    void *obj = xm_reflect_unwrap(recv);
    if (!xm_is_rfield(obj) || !key || !key->data) return xm_str_cstr("");
    XmReflectField *f = (XmReflectField *)obj;
    XmReflectTypeMeta *m = xm_rmeta_get(f->type_id, 0);
    if (!m || f->index < 0 || f->index >= m->field_count) return xm_str_cstr("");
    XmReflectFieldMeta *fm = &m->fields[f->index];
    for (int64_t i = 0; i < fm->tag_count; i++) {
        if (strcmp(fm->tags[i].key, key->data) == 0) {
            const char *v = fm->tags[i].value ? fm->tags[i].value : "";
            return xm_str_cstr(v);
        }
    }
    return xm_str_cstr("");
}

XmString *xm_reflect_method_name(void *recv) { return xm_reflect_name(recv); }
XmString *xm_reflect_member_name(void *recv) { return xm_reflect_name(recv); }

void *xm_reflect_member_value(void *recv) {
    void *obj = xm_reflect_unwrap(recv);
    if (!xm_is_rmember(obj)) return xm_box_i64(XM_TYPE_NIL, 0);
    XmReflectMember *f = (XmReflectMember *)obj;
    XmReflectTypeMeta *m = xm_rmeta_get(f->type_id, 0);
    if (!m || f->index < 0 || f->index >= m->member_count) return xm_box_i64(XM_TYPE_NIL, 0);
    return xm_box_i32(m->members[f->index].value);
}

typedef void *(*XmReflectThunk)(void *self, XmVector *args);

void *xm_reflect_call(void *recv, XmString *name, XmVector *args) {
    void *obj = xm_reflect_unwrap(recv);
    if (!xm_is_rtype(obj) || !name || !name->data) return NULL;
    XmReflectType *t = (XmReflectType *)obj;
    XmReflectTypeMeta *m = xm_rmeta_get(t->type_id, 0);
    if (!m) return NULL;
    void *self = xm_target_obj(t->target);
    for (int64_t i = 0; i < m->method_count; i++) {
        if (strcmp(m->methods[i].name, name->data) == 0 && m->methods[i].thunk) {
            XmReflectThunk fn = (XmReflectThunk)m->methods[i].thunk;
            return fn(self, args);
        }
    }
    xm_fatal("reflection method not found");
    return NULL;
}
