/* Node.js / V8-style string runtime. Included from runtime.c. */

enum {
    XM_STR_SEQ1 = 1,
    XM_STR_SEQ2 = 2,
    XM_STR_CONS = 3,
    XM_STR_SLICED = 4
};

#define XM_STR_MIN_CONS 13
#define XM_STR_MIN_SLICE 13

static void xm_string_dtor(void *p);
static XmString *xm_str_flatten(XmString *s);
static void xm_str_fill_utf8(XmString *s);
XmString *xm_str_concat(XmString *a, XmString *b);
int64_t xm_str_cmp(XmString *a, XmString *b);
int64_t xm_str_index_of_from(XmString *s, XmString *sub, int64_t from);
int64_t xm_str_starts_with_at(XmString *s, XmString *p, int64_t pos);
int64_t xm_str_ends_with_at(XmString *s, XmString *p, int64_t end);
XmString *xm_str_from_code_point_one(int64_t cp);
XmString *xm_str_substring(XmString *s, int64_t start, int64_t end);
int64_t xm_str_code_point_at(XmString *s, int64_t index);
XmVector *xm_str_split_limit(XmString *s, XmString *sep, int64_t limit);

XmTypeInfo xm_ti_string = {
    "string", XM_TYPE_STRING, XM_KIND_BUILTIN, -1, NULL, 0, xm_string_dtor, NULL, 0
};

static int xm_is_latin1_u16(const uint16_t *u, int64_t n) {
    for (int64_t i = 0; i < n; i++) {
        if (u[i] > 0xFF) return 0;
    }
    return 1;
}

static int64_t xm_utf8_to_u16(const char *s, int64_t n, uint16_t **out) {
    uint16_t *buf = (uint16_t *)malloc((size_t)(n * 2 + 1) * sizeof(uint16_t));
    if (!buf) xm_fatal("out of memory");
    int64_t o = 0;
    int64_t i = 0;
    while (i < n) {
        unsigned char c = (unsigned char)s[i];
        uint32_t cp = 0;
        int extra = 0;
        if (c < 0x80) { cp = c; extra = 0; }
        else if ((c >> 5) == 0x6) { cp = c & 0x1F; extra = 1; }
        else if ((c >> 4) == 0xE) { cp = c & 0x0F; extra = 2; }
        else if ((c >> 3) == 0x1E) { cp = c & 0x07; extra = 3; }
        else { cp = 0xFFFD; extra = 0; }
        if (i + extra >= n && extra > 0) { cp = 0xFFFD; extra = 0; }
        int ok = 1;
        for (int k = 1; k <= extra; k++) {
            unsigned char cc = (unsigned char)s[i + k];
            if ((cc & 0xC0) != 0x80) { ok = 0; break; }
            cp = (cp << 6) | (cc & 0x3F);
        }
        if (!ok) { cp = 0xFFFD; extra = 0; }
        i += extra + 1;
        if (cp > 0x10FFFF) cp = 0xFFFD;
        if (cp <= 0xFFFF) {
            buf[o++] = (uint16_t)cp;
        } else {
            cp -= 0x10000;
            buf[o++] = (uint16_t)(0xD800 + (cp >> 10));
            buf[o++] = (uint16_t)(0xDC00 + (cp & 0x3FF));
        }
    }
    *out = buf;
    return o;
}

static int64_t xm_u16_to_utf8(const uint16_t *u, int64_t n, char **out) {
    char *buf = (char *)malloc((size_t)n * 3 + 1);
    if (!buf) xm_fatal("out of memory");
    int64_t o = 0;
    for (int64_t i = 0; i < n; i++) {
        uint32_t cp = u[i];
        if (cp >= 0xD800 && cp <= 0xDBFF && i + 1 < n && u[i + 1] >= 0xDC00 && u[i + 1] <= 0xDFFF) {
            cp = 0x10000 + (((cp - 0xD800) << 10) | (u[i + 1] - 0xDC00));
            i++;
        } else if (cp >= 0xD800 && cp <= 0xDFFF) {
            cp = 0xFFFD;
        }
        if (cp < 0x80) buf[o++] = (char)cp;
        else if (cp < 0x800) {
            buf[o++] = (char)(0xC0 | (cp >> 6));
            buf[o++] = (char)(0x80 | (cp & 0x3F));
        } else if (cp < 0x10000) {
            buf[o++] = (char)(0xE0 | (cp >> 12));
            buf[o++] = (char)(0x80 | ((cp >> 6) & 0x3F));
            buf[o++] = (char)(0x80 | (cp & 0x3F));
        } else {
            buf[o++] = (char)(0xF0 | (cp >> 18));
            buf[o++] = (char)(0x80 | ((cp >> 12) & 0x3F));
            buf[o++] = (char)(0x80 | ((cp >> 6) & 0x3F));
            buf[o++] = (char)(0x80 | (cp & 0x3F));
        }
    }
    buf[o] = 0;
    *out = buf;
    return o;
}

static void xm_string_dtor(void *p) {
    XmString *s = (XmString *)p;
    if (s->kind == XM_STR_CONS) {
        xm_release(s->left);
        xm_release(s->right);
    } else if (s->kind == XM_STR_SLICED) {
        xm_release(s->left);
    }
    free(s->u8);
    free(s->u16);
    free(s->data);
    s->u8 = NULL;
    s->u16 = NULL;
    s->data = NULL;
}

static XmString *xm_str_alloc(void) {
    return (XmString *)xm_alloc((int64_t)sizeof(XmString), &xm_ti_string);
}

static XmString *xm_str_from_u16_owned(uint16_t *u, int64_t n) {
    XmString *s = xm_str_alloc();
    s->kind = XM_STR_SEQ2;
    s->len = n;
    s->u16 = u;
    s->u8 = NULL;
    s->data = NULL;
    s->byte_len = 0;
    s->left = s->right = NULL;
    s->offset = 0;
    if (xm_is_latin1_u16(u, n)) {
        s->kind = XM_STR_SEQ1;
        s->u8 = (uint8_t *)malloc((size_t)n + 1);
        if (!s->u8) xm_fatal("out of memory");
        for (int64_t i = 0; i < n; i++) s->u8[i] = (uint8_t)u[i];
        s->u8[n] = 0;
        free(s->u16);
        s->u16 = NULL;
    }
    xm_str_fill_utf8(s);
    return s;
}

XmString *xm_str_new(const char *data, int64_t byte_len) {
    if (!data) data = "";
    if (byte_len < 0) byte_len = (int64_t)strlen(data);
    uint16_t *u = NULL;
    int64_t n = xm_utf8_to_u16(data, byte_len, &u);
    return xm_str_from_u16_owned(u, n);
}

XmString *xm_str_new_cstr(const char *s) { return xm_str_new(s, s ? (int64_t)strlen(s) : 0); }

static XmString *xm_str_cstr(const char *s) {
    if (!s) s = "";
    return xm_str_new(s, (int64_t)strlen(s));
}

static uint16_t xm_str_unit_raw(XmString *s, int64_t i);

static void xm_str_copy_units(XmString *s, uint16_t *dst) {
    s = xm_str_flatten(s);
    if (s->kind == XM_STR_SEQ1) {
        for (int64_t i = 0; i < s->len; i++) dst[i] = s->u8[i];
    } else if (s->u16) {
        memcpy(dst, s->u16, (size_t)s->len * sizeof(uint16_t));
    }
}

static void xm_str_ensure(XmString *s) {
    if (!s || s->kind != 0) return;
    const char *utf8 = s->data ? s->data : "";
    int64_t nbytes = s->data ? s->byte_len : 0;
    uint16_t *u = NULL;
    int64_t n = xm_utf8_to_u16(utf8, nbytes, &u);
    s->len = n;
    s->u16 = u;
    s->kind = XM_STR_SEQ2;
    s->u8 = NULL;
    s->left = s->right = NULL;
    s->offset = 0;
    if (xm_is_latin1_u16(u, n)) {
        s->kind = XM_STR_SEQ1;
        s->u8 = (uint8_t *)malloc((size_t)n + 1);
        if (!s->u8) xm_fatal("out of memory");
        for (int64_t i = 0; i < n; i++) s->u8[i] = (uint8_t)u[i];
        s->u8[n] = 0;
        free(s->u16);
        s->u16 = NULL;
    }
}

static XmString *xm_str_flatten(XmString *s) {
    if (!s) xm_fatal("nil string");
    xm_str_ensure(s);
    if (s->kind == XM_STR_SEQ1 || s->kind == XM_STR_SEQ2) return s;
    uint16_t *u = (uint16_t *)malloc((size_t)(s->len + 1) * sizeof(uint16_t));
    if (!u) xm_fatal("out of memory");
    if (s->kind == XM_STR_CONS) {
        xm_str_copy_units(s->left, u);
        xm_str_copy_units(s->right, u + s->left->len);
        xm_release(s->left);
        xm_release(s->right);
        s->left = s->right = NULL;
    } else if (s->kind == XM_STR_SLICED) {
        XmString *p = xm_str_flatten(s->left);
        for (int64_t i = 0; i < s->len; i++) u[i] = xm_str_unit_raw(p, s->offset + i);
        xm_release(s->left);
        s->left = NULL;
    }
    s->u16 = u;
    s->kind = XM_STR_SEQ2;
    if (xm_is_latin1_u16(u, s->len)) {
        s->kind = XM_STR_SEQ1;
        s->u8 = (uint8_t *)malloc((size_t)s->len + 1);
        if (!s->u8) xm_fatal("out of memory");
        for (int64_t i = 0; i < s->len; i++) s->u8[i] = (uint8_t)u[i];
        s->u8[s->len] = 0;
        free(s->u16);
        s->u16 = NULL;
    }
    return s;
}

static uint16_t xm_str_unit_raw(XmString *s, int64_t i) {
    if (!s) xm_fatal("nil string");
    xm_str_ensure(s);
    if (s->kind == XM_STR_SEQ1) return s->u8[i];
    if (s->kind == XM_STR_SEQ2) return s->u16[i];
    if (s->kind == XM_STR_SLICED) return xm_str_unit_raw(s->left, s->offset + i);
    if (s->kind == XM_STR_CONS) {
        if (i < s->left->len) return xm_str_unit_raw(s->left, i);
        return xm_str_unit_raw(s->right, i - s->left->len);
    }
    return 0;
}

static void xm_str_fill_utf8(XmString *s) {
    if (!s) return;
    xm_str_ensure(s);
    if (s->data) return;
    s = xm_str_flatten(s);
    uint16_t *tmp = (uint16_t *)malloc((size_t)(s->len + 1) * sizeof(uint16_t));
    if (!tmp) xm_fatal("out of memory");
    xm_str_copy_units(s, tmp);
    s->byte_len = xm_u16_to_utf8(tmp, s->len, &s->data);
    free(tmp);
}

const char *xm_str_utf8(XmString *s) {
    if (!s) return "";
    xm_str_fill_utf8(s);
    return s->data ? s->data : "";
}

int64_t xm_str_utf8_len(XmString *s) {
    if (!s) return 0;
    xm_str_fill_utf8(s);
    return s->byte_len;
}

static const char *str_data_or_fatal(XmString *s) {
    if (!s) xm_fatal("nil string");
    return xm_str_utf8(s);
}

int64_t xm_str_len(XmString *s) {
    if (!s) xm_fatal("nil string");
    xm_str_ensure(s);
    return s->len;
}

int64_t xm_str_byte_len(XmString *s) {
    if (!s) xm_fatal("nil string");
    return xm_str_utf8_len(s);
}

int64_t xm_str_unit_at(XmString *s, int64_t index) {
    if (!s) xm_fatal("nil string");
    if (index < 0 || index >= s->len) xm_fatal("string index out of range");
    return xm_str_unit_raw(s, index);
}

XmString *xm_str_char_at_str(XmString *s, int64_t index) {
    if (!s) xm_fatal("nil string");
    if (index < 0 || index >= s->len) return xm_str_new("", 0);
    uint16_t *u = (uint16_t *)malloc(sizeof(uint16_t));
    if (!u) xm_fatal("out of memory");
    u[0] = xm_str_unit_raw(s, index);
    return xm_str_from_u16_owned(u, 1);
}

int64_t xm_str_is_well_formed(XmString *s) {
    if (!s) xm_fatal("nil string");
    for (int64_t i = 0; i < s->len; i++) {
        uint16_t u = xm_str_unit_raw(s, i);
        if (u >= 0xD800 && u <= 0xDBFF) {
            if (i + 1 >= s->len) return 0;
            uint16_t v = xm_str_unit_raw(s, i + 1);
            if (v < 0xDC00 || v > 0xDFFF) return 0;
            i++;
        } else if (u >= 0xDC00 && u <= 0xDFFF) {
            return 0;
        }
    }
    return 1;
}

XmString *xm_str_to_well_formed(XmString *s) {
    if (!s) xm_fatal("nil string");
    if (xm_str_is_well_formed(s)) {
        xm_retain(s);
        return s;
    }
    uint16_t *u = (uint16_t *)malloc((size_t)(s->len + 1) * sizeof(uint16_t));
    if (!u) xm_fatal("out of memory");
    for (int64_t i = 0; i < s->len; i++) {
        uint16_t x = xm_str_unit_raw(s, i);
        if (x >= 0xD800 && x <= 0xDBFF) {
            if (i + 1 < s->len) {
                uint16_t y = xm_str_unit_raw(s, i + 1);
                if (y >= 0xDC00 && y <= 0xDFFF) {
                    u[i] = x;
                    u[i + 1] = y;
                    i++;
                    continue;
                }
            }
            u[i] = 0xFFFD;
        } else if (x >= 0xDC00 && x <= 0xDFFF) {
            u[i] = 0xFFFD;
        } else {
            u[i] = x;
        }
    }
    return xm_str_from_u16_owned(u, s->len);
}

int64_t xm_str_locale_compare(XmString *a, XmString *b) {
    return xm_str_cmp(a, b);
}

XmString *xm_str_normalize(XmString *s, XmString *form) {
    if (!s) xm_fatal("nil string");
    const char *f = form ? xm_str_utf8(form) : "NFC";
    if (strcmp(f, "NFC") && strcmp(f, "NFD") && strcmp(f, "NFKC") && strcmp(f, "NFKD")) {
        xm_fatal("invalid normalization form");
    }
#ifdef __APPLE__
    xm_str_ensure(s);
    uint16_t *src = (uint16_t *)malloc((size_t)(s->len + 1) * sizeof(uint16_t));
    if (!src) xm_fatal("out of memory");
    xm_str_copy_units(s, src);
    CFMutableStringRef ms = CFStringCreateMutable(NULL, 0);
    if (!ms) xm_fatal("out of memory");
    if (s->len > 0) CFStringAppendCharacters(ms, (const UniChar *)src, (CFIndex)s->len);
    free(src);
    CFStringNormalizationForm nf = kCFStringNormalizationFormC;
    if (!strcmp(f, "NFD")) nf = kCFStringNormalizationFormD;
    else if (!strcmp(f, "NFKC")) nf = kCFStringNormalizationFormKC;
    else if (!strcmp(f, "NFKD")) nf = kCFStringNormalizationFormKD;
    CFStringNormalize(ms, nf);
    CFIndex n = CFStringGetLength(ms);
    uint16_t *out = (uint16_t *)malloc((size_t)(n + 1) * sizeof(uint16_t));
    if (!out) xm_fatal("out of memory");
    if (n > 0) CFStringGetCharacters(ms, CFRangeMake(0, n), (UniChar *)out);
    CFRelease(ms);
    return xm_str_from_u16_owned(out, (int64_t)n);
#else
    xm_retain(s);
    return s;
#endif
}

XmString *xm_str_concat_n(XmString *s, XmVector *parts) {
    XmString *acc = s;
    xm_retain(acc);
    int64_t n = parts ? parts->len : 0;
    for (int64_t i = 0; i < n; i++) {
        XmString *p = *(XmString **)xm_vec_get(parts, i);
        XmString *nxt = xm_str_concat(acc, p);
        xm_release(acc);
        acc = nxt;
    }
    return acc;
}

XmString *xm_str_raw(XmVector *parts, XmVector *subs) {
    int64_t np = parts ? parts->len : 0;
    int64_t ns = subs ? subs->len : 0;
    XmString *acc = np > 0 ? *(XmString **)xm_vec_get(parts, 0) : xm_str_new("", 0);
    if (np > 0) xm_retain(acc);
    for (int64_t i = 0; i < ns || i + 1 < np; i++) {
        if (i < ns) {
            XmString *sub = *(XmString **)xm_vec_get(subs, i);
            XmString *n = xm_str_concat(acc, sub);
            xm_release(acc);
            acc = n;
        }
        if (i + 1 < np) {
            XmString *p = *(XmString **)xm_vec_get(parts, i + 1);
            XmString *n = xm_str_concat(acc, p);
            xm_release(acc);
            acc = n;
        }
    }
    return acc;
}

XmString *xm_str_from_code_points(XmVector *cps) {
    XmString *acc = xm_str_new("", 0);
    int64_t n = cps ? cps->len : 0;
    for (int64_t i = 0; i < n; i++) {
        void *slot = xm_vec_get(cps, i);
        int64_t cp = 0;
        if (cps->elem_size == 4) cp = *(int32_t *)slot;
        else cp = *(int64_t *)slot;
        XmString *one = xm_str_from_code_point_one(cp);
        XmString *nxt = xm_str_concat(acc, one);
        xm_release(acc);
        xm_release(one);
        acc = nxt;
    }
    return acc;
}

XmString *xm_str_at(XmString *s, int64_t index) {
    if (!s) xm_fatal("nil string");
    if (index < 0) index += s->len;
    if (index < 0 || index >= s->len) xm_fatal("string index out of range");
    uint16_t *u = (uint16_t *)malloc(sizeof(uint16_t));
    if (!u) xm_fatal("out of memory");
    u[0] = xm_str_unit_raw(s, index);
    return xm_str_from_u16_owned(u, 1);
}

XmString *xm_str_index_str(XmString *s, int64_t index) {
    if (!s) xm_fatal("nil string");
    if (index < 0 || index >= s->len) xm_fatal("string index out of range");
    return xm_str_at(s, index);
}

int64_t xm_str_char_code_at(XmString *s, int64_t index) {
    return xm_str_unit_at(s, index);
}

int64_t xm_str_code_point_at(XmString *s, int64_t index) {
    if (!s) xm_fatal("nil string");
    if (index < 0 || index >= s->len) xm_fatal("string index out of range");
    uint16_t first = xm_str_unit_raw(s, index);
    if (first >= 0xD800 && first <= 0xDBFF && index + 1 < s->len) {
        uint16_t second = xm_str_unit_raw(s, index + 1);
        if (second >= 0xDC00 && second <= 0xDFFF) {
            return 0x10000 + (((int64_t)first - 0xD800) << 10) + (second - 0xDC00);
        }
    }
    return first;
}

int64_t xm_str_cp_count(XmString *s) {
    if (!s) xm_fatal("nil string");
    int64_t n = 0;
    for (int64_t i = 0; i < s->len; ) {
        uint16_t first = xm_str_unit_raw(s, i);
        if (first >= 0xD800 && first <= 0xDBFF && i + 1 < s->len) {
            uint16_t second = xm_str_unit_raw(s, i + 1);
            if (second >= 0xDC00 && second <= 0xDFFF) { i += 2; n++; continue; }
        }
        i++;
        n++;
    }
    return n;
}

XmString *xm_str_cp_at(XmString *s, int64_t cp_index) {
    if (!s) xm_fatal("nil string");
    int64_t n = 0;
    for (int64_t i = 0; i < s->len; ) {
        int64_t start = i;
        uint16_t first = xm_str_unit_raw(s, i);
        int64_t adv = 1;
        if (first >= 0xD800 && first <= 0xDBFF && i + 1 < s->len) {
            uint16_t second = xm_str_unit_raw(s, i + 1);
            if (second >= 0xDC00 && second <= 0xDFFF) adv = 2;
        }
        if (n == cp_index) {
            uint16_t *u = (uint16_t *)malloc((size_t)adv * sizeof(uint16_t));
            if (!u) xm_fatal("out of memory");
            for (int64_t k = 0; k < adv; k++) u[k] = xm_str_unit_raw(s, start + k);
            return xm_str_from_u16_owned(u, adv);
        }
        i += adv;
        n++;
    }
    xm_fatal("string index out of range");
    return NULL;
}

XmString *xm_str_concat(XmString *a, XmString *b) {
    if (!a) a = xm_str_new("", 0);
    if (!b) b = xm_str_new("", 0);
    xm_str_ensure(a);
    xm_str_ensure(b);
    int64_t n = a->len + b->len;
    if (n < XM_STR_MIN_CONS) {
        uint16_t *u = (uint16_t *)malloc((size_t)(n + 1) * sizeof(uint16_t));
        if (!u) xm_fatal("out of memory");
        for (int64_t i = 0; i < a->len; i++) u[i] = xm_str_unit_raw(a, i);
        for (int64_t i = 0; i < b->len; i++) u[a->len + i] = xm_str_unit_raw(b, i);
        return xm_str_from_u16_owned(u, n);
    }
    XmString *s = xm_str_alloc();
    s->kind = XM_STR_CONS;
    s->len = n;
    s->left = a;
    s->right = b;
    xm_retain(a);
    xm_retain(b);
    s->u8 = NULL;
    s->u16 = NULL;
    s->data = NULL;
    s->byte_len = 0;
    s->offset = 0;
    return s;
}

static int64_t xm_str_cmp_units(XmString *a, XmString *b) {
    int64_t n = a->len < b->len ? a->len : b->len;
    for (int64_t i = 0; i < n; i++) {
        uint16_t ua = xm_str_unit_raw(a, i), ub = xm_str_unit_raw(b, i);
        if (ua < ub) return -1;
        if (ua > ub) return 1;
    }
    if (a->len < b->len) return -1;
    if (a->len > b->len) return 1;
    return 0;
}

int64_t xm_str_eq(XmString *a, XmString *b) {
    if (a == b) return 1;
    if (!a || !b) return 0;
    if (a->len != b->len) return 0;
    return xm_str_cmp_units(a, b) == 0;
}

int64_t xm_str_cmp(XmString *a, XmString *b) {
    if (a == b) return 0;
    if (!a) return -1;
    if (!b) return 1;
    return xm_str_cmp_units(a, b);
}

static int64_t xm_clamp_index(int64_t i, int64_t len, int neg_from_end) {
    if (neg_from_end && i < 0) i += len;
    if (i < 0) i = 0;
    if (i > len) i = len;
    return i;
}

XmString *xm_str_slice(XmString *s, int64_t start, int64_t end, int64_t has_end) {
    if (!s) xm_fatal("nil string");
    if (start < 0) start += s->len;
    if (!has_end) end = s->len;
    else if (end < 0) end += s->len;
    if (start < 0) start = 0;
    if (end > s->len) end = s->len;
    if (end < start) end = start;
    int64_t n = end - start;
    if (n <= 0) return xm_str_new("", 0);
    XmString *parent = s;
    int32_t off = (int32_t)start;
    if (s->kind == XM_STR_SLICED) {
        parent = s->left;
        off = s->offset + (int32_t)start;
    } else if (s->kind == XM_STR_CONS) {
        parent = xm_str_flatten(s);
        off = (int32_t)start;
    }
    if (n < XM_STR_MIN_SLICE) {
        uint16_t *u = (uint16_t *)malloc((size_t)n * sizeof(uint16_t));
        if (!u) xm_fatal("out of memory");
        for (int64_t i = 0; i < n; i++) u[i] = xm_str_unit_raw(parent, off + i);
        return xm_str_from_u16_owned(u, n);
    }
    XmString *r = xm_str_alloc();
    r->kind = XM_STR_SLICED;
    r->len = n;
    r->left = parent;
    xm_retain(parent);
    r->right = NULL;
    r->offset = off;
    r->u8 = NULL;
    r->u16 = NULL;
    r->data = NULL;
    r->byte_len = 0;
    return r;
}

XmString *xm_str_substring(XmString *s, int64_t start, int64_t end) {
    if (!s) xm_fatal("nil string");
    if (start < 0) start = 0;
    if (end < 0) end = 0;
    if (start > s->len) start = s->len;
    if (end > s->len) end = s->len;
    if (start > end) { int64_t t = start; start = end; end = t; }
    return xm_str_slice(s, start, end, 1);
}

static int64_t xm_str_find_from(XmString *s, XmString *sub, int64_t from) {
    if (from < 0) from = 0;
    if (sub->len == 0) return from > s->len ? s->len : from;
    if (from > s->len) return -1;
    for (int64_t i = from; i + sub->len <= s->len; i++) {
        int64_t k = 0;
        while (k < sub->len && xm_str_unit_raw(s, i + k) == xm_str_unit_raw(sub, k)) k++;
        if (k == sub->len) return i;
    }
    return -1;
}

int64_t xm_str_index_of(XmString *s, XmString *sub) {
    return xm_str_index_of_from(s, sub, 0);
}

int64_t xm_str_index_of_from(XmString *s, XmString *sub, int64_t from) {
    if (!s || !sub) xm_fatal("nil string");
    return xm_str_find_from(s, sub, from);
}

int64_t xm_str_last_index_of(XmString *s, XmString *sub, int64_t from) {
    if (!s || !sub) xm_fatal("nil string");
    if (from < 0 || from > s->len) from = s->len;
    if (sub->len == 0) return from < 0 ? 0 : from;
    int64_t start = from;
    if (start > s->len - sub->len) start = s->len - sub->len;
    for (int64_t i = start; i >= 0; i--) {
        int64_t k = 0;
        while (k < sub->len && xm_str_unit_raw(s, i + k) == xm_str_unit_raw(sub, k)) k++;
        if (k == sub->len) return i;
    }
    return -1;
}

int64_t xm_str_includes(XmString *s, XmString *sub, int64_t from) {
    return xm_str_index_of_from(s, sub, from) >= 0;
}

int64_t xm_str_contains(XmString *s, XmString *sub) { return xm_str_includes(s, sub, 0); }

int64_t xm_str_starts_with(XmString *s, XmString *p) {
    return xm_str_starts_with_at(s, p, 0);
}

int64_t xm_str_starts_with_at(XmString *s, XmString *p, int64_t pos) {
    if (!s || !p) xm_fatal("nil string");
    if (pos < 0) pos = 0;
    if (pos + p->len > s->len) return 0;
    for (int64_t i = 0; i < p->len; i++) {
        if (xm_str_unit_raw(s, pos + i) != xm_str_unit_raw(p, i)) return 0;
    }
    return 1;
}

int64_t xm_str_ends_with(XmString *s, XmString *p) {
    return xm_str_ends_with_at(s, p, s ? s->len : 0);
}

int64_t xm_str_ends_with_at(XmString *s, XmString *p, int64_t end) {
    if (!s || !p) xm_fatal("nil string");
    if (end < 0 || end > s->len) end = s->len;
    if (end < p->len) return 0;
    int64_t pos = end - p->len;
    for (int64_t i = 0; i < p->len; i++) {
        if (xm_str_unit_raw(s, pos + i) != xm_str_unit_raw(p, i)) return 0;
    }
    return 1;
}

XmVector *xm_str_split(XmString *s, XmString *sep) {
    return xm_str_split_limit(s, sep, -1);
}

XmVector *xm_str_split_limit(XmString *s, XmString *sep, int64_t limit) {
    if (!s || !sep) xm_fatal("nil string");
    XmVector *v = xm_vec_new((int64_t)sizeof(void *), 1);
    if (limit == 0) return v;
    if (sep->len == 0) {
        int64_t n = limit < 0 ? s->len : (limit < s->len ? limit : s->len);
        for (int64_t i = 0; i < n; i++) {
            XmString *part = xm_str_at(s, i);
            xm_vec_push(v, &part);
            xm_release(part);
        }
        return v;
    }
    int64_t start = 0;
    int64_t count = 0;
    while (start <= s->len) {
        if (limit >= 0 && count + 1 >= limit) break;
        int64_t pos = xm_str_find_from(s, sep, start);
        if (pos < 0) break;
        XmString *part = xm_str_slice(s, start, pos, 1);
        xm_vec_push(v, &part);
        xm_release(part);
        count++;
        start = pos + sep->len;
    }
    XmString *last = xm_str_slice(s, start, s->len, 1);
    xm_vec_push(v, &last);
    xm_release(last);
    return v;
}

static int xm_is_es_ws(uint16_t c) {
    switch (c) {
    case 0x09: case 0x0A: case 0x0B: case 0x0C: case 0x0D: case 0x20:
    case 0xA0: case 0x1680: case 0x2028: case 0x2029: case 0x202F:
    case 0x205F: case 0x3000: case 0xFEFF:
        return 1;
    default:
        return c >= 0x2000 && c <= 0x200A;
    }
}

XmString *xm_str_trim_start(XmString *s) {
    if (!s) xm_fatal("nil string");
    int64_t i = 0;
    while (i < s->len && xm_is_es_ws(xm_str_unit_raw(s, i))) i++;
    return xm_str_slice(s, i, s->len, 1);
}

XmString *xm_str_trim_end(XmString *s) {
    if (!s) xm_fatal("nil string");
    int64_t i = s->len;
    while (i > 0 && xm_is_es_ws(xm_str_unit_raw(s, i - 1))) i--;
    return xm_str_slice(s, 0, i, 1);
}

XmString *xm_str_trim(XmString *s) {
    XmString *a = xm_str_trim_start(s);
    XmString *b = xm_str_trim_end(a);
    xm_release(a);
    return b;
}

static uint16_t xm_u16_tolower(uint16_t c) {
    if (c >= 'A' && c <= 'Z') return (uint16_t)(c + 32);
    if (c >= 0xC0 && c <= 0xD6) return (uint16_t)(c + 32);
    if (c >= 0xD8 && c <= 0xDE) return (uint16_t)(c + 32);
    if (c >= 0x391 && c <= 0x3A1) return (uint16_t)(c + 32);
    if (c >= 0x3A3 && c <= 0x3AB) return (uint16_t)(c + 32);
    if (c >= 0x410 && c <= 0x42F) return (uint16_t)(c + 32);
    return c;
}

static uint16_t xm_u16_toupper(uint16_t c) {
    if (c >= 'a' && c <= 'z') return (uint16_t)(c - 32);
    if (c >= 0xE0 && c <= 0xF6) return (uint16_t)(c - 32);
    if (c >= 0xF8 && c <= 0xFE) return (uint16_t)(c - 32);
    if (c >= 0x3B1 && c <= 0x3C1) return (uint16_t)(c - 32);
    if (c >= 0x3C3 && c <= 0x3CB) return (uint16_t)(c - 32);
    if (c >= 0x430 && c <= 0x44F) return (uint16_t)(c - 32);
    return c;
}

XmString *xm_str_to_lower_case(XmString *s) {
    if (!s) xm_fatal("nil string");
    uint16_t *u = (uint16_t *)malloc((size_t)(s->len + 1) * sizeof(uint16_t));
    if (!u) xm_fatal("out of memory");
    for (int64_t i = 0; i < s->len; i++) u[i] = xm_u16_tolower(xm_str_unit_raw(s, i));
    return xm_str_from_u16_owned(u, s->len);
}

XmString *xm_str_to_upper_case(XmString *s) {
    if (!s) xm_fatal("nil string");
    uint16_t *u = (uint16_t *)malloc((size_t)(s->len + 1) * sizeof(uint16_t));
    if (!u) xm_fatal("out of memory");
    for (int64_t i = 0; i < s->len; i++) u[i] = xm_u16_toupper(xm_str_unit_raw(s, i));
    return xm_str_from_u16_owned(u, s->len);
}

XmString *xm_str_to_lower(XmString *s) { return xm_str_to_lower_case(s); }
XmString *xm_str_to_upper(XmString *s) { return xm_str_to_upper_case(s); }

static XmString *xm_str_expand_repl(XmString *s, XmString *nw, int64_t pos, int64_t match_len) {
    XmString *acc = xm_str_new("", 0);
    int64_t i = 0;
    while (i < nw->len) {
        uint16_t u = xm_str_unit_raw(nw, i);
        if (u == '$' && i + 1 < nw->len) {
            uint16_t n = xm_str_unit_raw(nw, i + 1);
            XmString *piece = NULL;
            if (n == '$') {
                uint16_t *one = (uint16_t *)malloc(sizeof(uint16_t));
                if (!one) xm_fatal("out of memory");
                one[0] = '$';
                piece = xm_str_from_u16_owned(one, 1);
            } else if (n == '&') {
                piece = xm_str_slice(s, pos, pos + match_len, 1);
            } else if (n == '`') {
                piece = xm_str_slice(s, 0, pos, 1);
            } else if (n == '\'') {
                piece = xm_str_slice(s, pos + match_len, s->len, 1);
            }
            if (piece) {
                XmString *nxt = xm_str_concat(acc, piece);
                xm_release(acc);
                xm_release(piece);
                acc = nxt;
                i += 2;
                continue;
            }
        }
        XmString *ch = xm_str_at(nw, i);
        XmString *nxt = xm_str_concat(acc, ch);
        xm_release(acc);
        xm_release(ch);
        acc = nxt;
        i++;
    }
    return acc;
}

static XmString *xm_str_replace_impl(XmString *s, XmString *old, XmString *nw, int all) {
    if (!s || !old || !nw) xm_fatal("nil string");
    xm_str_ensure(s);
    xm_str_ensure(old);
    xm_str_ensure(nw);
    if (old->len == 0) {
        XmString *exp = xm_str_expand_repl(s, nw, 0, 0);
        if (!all) {
            XmString *out = xm_str_concat(exp, s);
            xm_release(exp);
            return out;
        }
        xm_release(exp);
        XmString *acc = xm_str_new("", 0);
        for (int64_t i = 0; i < s->len; i++) {
            XmString *piece = xm_str_expand_repl(s, nw, i, 0);
            XmString *ch = xm_str_at(s, i);
            XmString *t1 = xm_str_concat(acc, piece);
            XmString *t2 = xm_str_concat(t1, ch);
            xm_release(acc); xm_release(t1); xm_release(ch); xm_release(piece);
            acc = t2;
        }
        XmString *tail = xm_str_expand_repl(s, nw, s->len, 0);
        XmString *t3 = xm_str_concat(acc, tail);
        xm_release(acc);
        xm_release(tail);
        return t3;
    }
    XmString *acc = xm_str_new("", 0);
    int64_t i = 0;
    int replaced = 0;
    while (i < s->len) {
        int64_t pos = xm_str_find_from(s, old, i);
        if (pos < 0 || (!all && replaced)) break;
        XmString *mid = xm_str_slice(s, i, pos, 1);
        XmString *piece = xm_str_expand_repl(s, nw, pos, old->len);
        XmString *t1 = xm_str_concat(acc, mid);
        XmString *t2 = xm_str_concat(t1, piece);
        xm_release(acc); xm_release(mid); xm_release(t1); xm_release(piece);
        acc = t2;
        i = pos + old->len;
        replaced = 1;
        if (!all) break;
    }
    XmString *tail = xm_str_slice(s, i, s->len, 1);
    XmString *out = xm_str_concat(acc, tail);
    xm_release(acc);
    xm_release(tail);
    return out;
}

XmString *xm_str_replace(XmString *s, XmString *old, XmString *nw) {
    return xm_str_replace_impl(s, old, nw, 0);
}

XmString *xm_str_replace_all(XmString *s, XmString *old, XmString *nw) {
    return xm_str_replace_impl(s, old, nw, 1);
}

XmString *xm_str_repeat(XmString *s, int64_t count) {
    if (!s) xm_fatal("nil string");
    if (count < 0) xm_fatal("invalid repeat count");
    XmString *acc = xm_str_new("", 0);
    for (int64_t i = 0; i < count; i++) {
        XmString *n = xm_str_concat(acc, s);
        xm_release(acc);
        acc = n;
    }
    return acc;
}

static XmString *xm_str_pad(XmString *s, int64_t target, XmString *pad, int at_start) {
    if (!s) xm_fatal("nil string");
    if (!pad) pad = xm_str_new(" ", 1);
    if (target <= s->len || pad->len == 0) {
        xm_retain(s);
        return s;
    }
    int64_t need = target - s->len;
    XmString *fill = xm_str_new("", 0);
    while (fill->len < need) {
        XmString *n = xm_str_concat(fill, pad);
        xm_release(fill);
        fill = n;
    }
    XmString *cut = xm_str_slice(fill, 0, need, 1);
    xm_release(fill);
    XmString *out = at_start ? xm_str_concat(cut, s) : xm_str_concat(s, cut);
    xm_release(cut);
    return out;
}

XmString *xm_str_pad_start(XmString *s, int64_t target, XmString *pad) {
    return xm_str_pad(s, target, pad, 1);
}
XmString *xm_str_pad_end(XmString *s, int64_t target, XmString *pad) {
    return xm_str_pad(s, target, pad, 0);
}

XmString *xm_str_from_char_code(XmVector *codes) {
    int64_t n = codes ? codes->len : 0;
    uint16_t *u = (uint16_t *)malloc((size_t)(n + 1) * sizeof(uint16_t));
    if (!u) xm_fatal("out of memory");
    for (int64_t i = 0; i < n; i++) {
        void *slot = xm_vec_get(codes, i);
        int64_t v = 0;
        if (codes->elem_size == 4) v = *(int32_t *)slot;
        else if (codes->elem_size == 8) v = *(int64_t *)slot;
        else v = *(int64_t *)slot;
        u[i] = (uint16_t)(v & 0xFFFF);
    }
    return xm_str_from_u16_owned(u, n);
}

XmString *xm_str_from_code_point_one(int64_t cp) {
    if (cp < 0 || cp > 0x10FFFF || (cp >= 0xD800 && cp <= 0xDFFF)) xm_fatal("invalid code point");
    if (cp <= 0xFFFF) {
        uint16_t *u = (uint16_t *)malloc(sizeof(uint16_t));
        u[0] = (uint16_t)cp;
        return xm_str_from_u16_owned(u, 1);
    }
    uint16_t *u = (uint16_t *)malloc(2 * sizeof(uint16_t));
    cp -= 0x10000;
    u[0] = (uint16_t)(0xD800 + (cp >> 10));
    u[1] = (uint16_t)(0xDC00 + (cp & 0x3FF));
    return xm_str_from_u16_owned(u, 2);
}

/* Compatibility: old substring(start, length) used by leftover codegen. */
XmString *xm_str_substring_len(XmString *s, int64_t start, int64_t length) {
    if (length < 0) return xm_str_substring(s, start, s ? s->len : 0);
    return xm_str_substring(s, start, start + length);
}

int64_t xm_str_char_at(XmString *s, int64_t index) {
    return xm_str_code_point_at(s, index);
}
