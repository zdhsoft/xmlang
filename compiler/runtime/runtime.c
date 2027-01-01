/*
 * xmcpp runtime library (C implementation).
 *
 * The generated LLVM IR links against this runtime statically. All heap
 * objects start with XmHeader { refcount, XmTypeInfo* } so a single
 * retain/release pair manages strings, containers, boxes, closures and user
 * objects.
 */
#ifndef _XOPEN_SOURCE
#define _XOPEN_SOURCE 700
#endif
#ifdef __APPLE__
#ifndef _DARWIN_C_SOURCE
#define _DARWIN_C_SOURCE 1
#endif
#endif
#include <stdio.h>
#include <stdlib.h>
#include <stdint.h>
#include <string.h>
#include <math.h>
#include <ctype.h>
#include <setjmp.h>
#include <errno.h>
#include <time.h>
#include <unistd.h>
#include <fcntl.h>
#include <pthread.h>

/* ------------------------------------------------------------------ */
/* Type info and reference counting                                    */
/* ------------------------------------------------------------------ */

typedef struct XmHeader XmHeader;
typedef struct XmTypeInfo XmTypeInfo;

typedef struct XmMethodEntry {
    int64_t id;
    void *fn;
} XmMethodEntry;

struct XmTypeInfo {
    const char *name;
    int64_t type_id;
    int64_t kind; /* 1 class, 2 struct, 3 interface, 4 enum, 5 builtin, 6 error, 7 runtime */
    int64_t parent_id;
    const int64_t *ifaces;
    int64_t iface_count;
    void (*dtor)(void *);
    const XmMethodEntry *methods;
    int64_t method_count;
};

struct XmHeader {
    int64_t rc;
    XmTypeInfo *ti;
};

enum {
    XM_KIND_CLASS = 1,
    XM_KIND_STRUCT = 2,
    XM_KIND_INTERFACE = 3,
    XM_KIND_ENUM = 4,
    XM_KIND_BUILTIN = 5,
    XM_KIND_ERROR = 6,
    XM_KIND_RUNTIME = 7
};

/* Well-known method ids shared with codegen. */
enum {
    XM_METHOD_TO_STRING = 1,
    XM_METHOD_CODE = 2,
    XM_METHOD_MESSAGE = 3,
    XM_METHOD_NAME = 4
};

/* Fixed builtin type ids used by unknown boxes. */
enum {
    XM_TYPE_NIL = 0,
    XM_TYPE_VOID = 1,
    XM_TYPE_BOOL = 2,
    XM_TYPE_I8 = 3,
    XM_TYPE_I16 = 4,
    XM_TYPE_I32 = 5,
    XM_TYPE_I64 = 6,
    XM_TYPE_I128 = 7,
    XM_TYPE_U8 = 8,
    XM_TYPE_U16 = 9,
    XM_TYPE_U32 = 10,
    XM_TYPE_U64 = 11,
    XM_TYPE_U128 = 12,
    XM_TYPE_BYTE = 13,
    XM_TYPE_CHAR = 14,
    XM_TYPE_F64 = 15,
    XM_TYPE_STRING = 16,
    XM_TYPE_DECIMAL = 17,
    XM_TYPE_UNKNOWN = 18,
    XM_TYPE_POINTER = 26,
    XM_TYPE_USER_BASE = 100
};

void xm_fatal(const char *msg) {
    fprintf(stderr, "runtime error: %s\n", msg);
    fflush(stderr);
    exit(1);
}

void xm_null_deref(void) {
    xm_fatal("null reference dereference");
}

void *xm_alloc(int64_t size, XmTypeInfo *ti) {
    if (size < (int64_t)sizeof(XmHeader)) {
        size = (int64_t)sizeof(XmHeader);
    }
    size_t total = (size_t)((size + 15) & ~((int64_t)15));
    XmHeader *h = (XmHeader *)calloc(1, total);
    if (!h) {
        xm_fatal("out of memory");
    }
    h->rc = 1;
    h->ti = ti;
    return (void *)h;
}

void xm_retain(void *p) {
    if (!p) {
        return;
    }
    XmHeader *h = (XmHeader *)p;
    if (h->rc < 0) {
        return;
    }
    __atomic_add_fetch(&h->rc, 1, __ATOMIC_SEQ_CST);
}

void xm_release(void *p) {
    if (!p) {
        return;
    }
    XmHeader *h = (XmHeader *)p;
    if (h->rc < 0) {
        return;
    }
    int64_t r = __atomic_sub_fetch(&h->rc, 1, __ATOMIC_SEQ_CST);
    if (r == 0) {
        if (h->ti && h->ti->dtor) {
            h->ti->dtor(h);
        }
        free(h);
    }
}

static XmTypeInfo *xm_ti_of(void *p) {
    if (!p) {
        return NULL;
    }
    return ((XmHeader *)p)->ti;
}

int64_t xm_obj_implements_error(void *p) {
    XmTypeInfo *ti = xm_ti_of(p);
    if (!ti) {
        return 0;
    }
    if (ti->kind == XM_KIND_ERROR) {
        return 1;
    }
    for (int64_t i = 0; i < ti->method_count; i++) {
        if (ti->methods[i].id == XM_METHOD_CODE) {
            for (int64_t j = 0; j < ti->method_count; j++) {
                if (ti->methods[j].id == XM_METHOD_MESSAGE) {
                    return 1;
                }
            }
        }
    }
    return 0;
}

void *xm_lookup_method(void *obj, int64_t method_id) {
    XmTypeInfo *ti = xm_ti_of(obj);
    if (!ti) {
        return NULL;
    }
    while (ti) {
        for (int64_t i = 0; i < ti->method_count; i++) {
            if (ti->methods[i].id == method_id) {
                return ti->methods[i].fn;
            }
        }
        if (ti->parent_id <= 0) {
            break;
        }
        /* Parent lookup is resolved by walking the registry below. */
        break;
    }
    /* Linear lookup through all methods already includes inherited entries
       because the code generator merges base method tables into derived
       classes. */
    return NULL;
}

void xm_method_missing(void) {
    xm_fatal("method not found on object");
}

/* ------------------------------------------------------------------ */
/* UTF-8 string                                                        */
/* ------------------------------------------------------------------ */

typedef struct XmString {
    XmHeader h;
    int64_t len;      /* Unicode code points */
    int64_t byte_len; /* UTF-8 bytes */
    char *data;
} XmString;

static int64_t utf8_len(const char *s, int64_t n) {
    int64_t c = 0;
    for (int64_t i = 0; i < n; i++) {
        if (((unsigned char)s[i] & 0xC0) != 0x80) {
            c++;
        }
    }
    return c;
}

static void xm_string_dtor(void *p) {
    XmString *s = (XmString *)p;
    free(s->data);
    s->data = NULL;
}

XmTypeInfo xm_ti_string = {
    "string", XM_TYPE_STRING, XM_KIND_BUILTIN, -1, NULL, 0, xm_string_dtor, NULL, 0
};

XmString *xm_str_new(const char *data, int64_t byte_len) {
    if (byte_len < 0) {
        byte_len = strlen(data);
    }
    XmString *s = (XmString *)xm_alloc((int64_t)sizeof(XmString), &xm_ti_string);
    s->byte_len = byte_len;
    s->len = utf8_len(data, byte_len);
    s->data = (char *)malloc((size_t)byte_len + 1);
    if (!s->data) {
        xm_fatal("out of memory");
    }
    if (byte_len > 0) {
        memcpy(s->data, data, (size_t)byte_len);
    }
    s->data[byte_len] = '\0';
    return s;
}

XmString *xm_str_new_cstr(const char *s) { return xm_str_new(s, (int64_t)strlen(s)); }

static XmString *xm_str_cstr(const char *s) {
    if (!s) {
        s = "";
    }
    return xm_str_new(s, (int64_t)strlen(s));
}

static const char *str_data_or_fatal(XmString *s) {
    if (!s) {
        xm_fatal("nil string");
    }
    return s->data ? s->data : "";
}

int64_t xm_str_len(XmString *s) {
    if (!s) xm_fatal("nil string");
    return s->len;
}

int64_t xm_str_byte_len(XmString *s) {
    if (!s) xm_fatal("nil string");
    return s->byte_len;
}

XmString *xm_str_concat(XmString *a, XmString *b) {
    const char *da = str_data_or_fatal(a);
    const char *db = str_data_or_fatal(b);
    int64_t na = a->byte_len, nb = b->byte_len;
    char *buf = (char *)malloc((size_t)(na + nb) + 1);
    if (!buf) xm_fatal("out of memory");
    memcpy(buf, da, (size_t)na);
    memcpy(buf + na, db, (size_t)nb);
    buf[na + nb] = '\0';
    XmString *r = xm_str_new(buf, na + nb);
    free(buf);
    return r;
}

int64_t xm_str_eq(XmString *a, XmString *b) {
    if (a == b) return 1;
    if (!a || !b) return 0;
    if (a->byte_len != b->byte_len) return 0;
    return memcmp(a->data, b->data, (size_t)a->byte_len) == 0;
}

int64_t xm_str_cmp(XmString *a, XmString *b) {
    if (a == b) return 0;
    if (!a) return -1;
    if (!b) return 1;
    int64_t n = a->byte_len < b->byte_len ? a->byte_len : b->byte_len;
    int r = memcmp(a->data, b->data, (size_t)n);
    if (r < 0) return -1;
    if (r > 0) return 1;
    if (a->byte_len < b->byte_len) return -1;
    if (a->byte_len > b->byte_len) return 1;
    return 0;
}

static int64_t utf8_offset_of_cp(const char *s, int64_t byte_len, int64_t cp_idx) {
    int64_t cp = 0;
    for (int64_t i = 0; i < byte_len; i++) {
        if (((unsigned char)s[i] & 0xC0) != 0x80) {
            if (cp == cp_idx) return i;
            cp++;
        }
    }
    return byte_len;
}

int64_t xm_str_char_at(XmString *s, int64_t index) {
    if (!s) xm_fatal("nil string");
    if (index < 0 || index >= s->len) xm_fatal("string index out of range");
    int64_t off = utf8_offset_of_cp(s->data, s->byte_len, index);
    unsigned char c = (unsigned char)s->data[off];
    int64_t cp = 0;
    int extra = 0;
    if (c < 0x80) { cp = c; extra = 0; }
    else if ((c >> 5) == 0x6) { cp = c & 0x1F; extra = 1; }
    else if ((c >> 4) == 0xE) { cp = c & 0x0F; extra = 2; }
    else if ((c >> 3) == 0x1E) { cp = c & 0x07; extra = 3; }
    else { cp = c; }
    for (int i = 1; i <= extra && off + i < s->byte_len; i++) {
        cp = (cp << 6) | ((unsigned char)s->data[off + i] & 0x3F);
    }
    return cp;
}

XmString *xm_str_substring(XmString *s, int64_t start, int64_t length) {
    if (!s) xm_fatal("nil string");
    if (start < 0) start = 0;
    if (start > s->len) start = s->len;
    int64_t end = s->len;
    if (length >= 0) {
        end = start + length;
        if (end > s->len) end = s->len;
    }
    int64_t so = utf8_offset_of_cp(s->data, s->byte_len, start);
    int64_t eo = utf8_offset_of_cp(s->data, s->byte_len, end);
    return xm_str_new(s->data + so, eo - so);
}

int64_t xm_str_contains(XmString *s, XmString *sub) {
    if (!s || !sub) xm_fatal("nil string");
    if (sub->byte_len == 0) return 1;
    return strstr(s->data, sub->data) != NULL;
}

int64_t xm_str_starts_with(XmString *s, XmString *p) {
    if (!s || !p) xm_fatal("nil string");
    if (p->byte_len > s->byte_len) return 0;
    return memcmp(s->data, p->data, (size_t)p->byte_len) == 0;
}

int64_t xm_str_ends_with(XmString *s, XmString *p) {
    if (!s || !p) xm_fatal("nil string");
    if (p->byte_len > s->byte_len) return 0;
    return memcmp(s->data + s->byte_len - p->byte_len, p->data, (size_t)p->byte_len) == 0;
}

int64_t xm_str_index_of(XmString *s, XmString *sub) {
    if (!s || !sub) xm_fatal("nil string");
    if (sub->byte_len == 0) return 0;
    char *pos = strstr(s->data, sub->data);
    if (!pos) return -1;
    return utf8_len(s->data, (int64_t)(pos - s->data));
}

/* forward vector declarations */
typedef struct XmVector {
    XmHeader h;
    int64_t len;
    int64_t cap;
    int64_t elem_size;
    int64_t elem_ref;
    int64_t elem_tid;
    char *data;
} XmVector;

static void xm_vector_dtor(void *p);

XmVector *xm_vec_new(int64_t elem_size, int64_t elem_ref);
void xm_vec_push(XmVector *v, const void *val);

XmVector *xm_str_split(XmString *s, XmString *sep) {
    if (!s || !sep) xm_fatal("nil string");
    XmVector *v = xm_vec_new((int64_t)sizeof(void *), 1);
    /* Simple split including empty separator behaviour: split by one char if
       sep has multiple bytes, match exact bytes. */
    const char *data = s->data;
    int64_t blen = s->byte_len;
    if (sep->byte_len == 0) {
        int64_t start = 0;
        for (int64_t i = 0; i <= blen; i++) {
            if (i == blen || ((data[i] & 0xC0) != 0x80 && i > start)) {
                XmString *part = xm_str_new(data + start, i - start);
                xm_vec_push(v, &part);
                xm_release(part);
                start = i;
            }
        }
        return v;
    }
    int64_t start = 0;
    for (int64_t i = 0; i + sep->byte_len <= blen; ) {
        if (memcmp(data + i, sep->data, (size_t)sep->byte_len) == 0) {
            XmString *part = xm_str_new(data + start, i - start);
            xm_vec_push(v, &part);
            xm_release(part);
            i += sep->byte_len;
            start = i;
        } else {
            i++;
        }
    }
    XmString *last = xm_str_new(data + start, blen - start);
    xm_vec_push(v, &last);
    xm_release(last);
    return v;
}

XmString *xm_str_trim(XmString *s) {
    if (!s) xm_fatal("nil string");
    int64_t start = 0, end = s->byte_len;
    while (start < end && isspace((unsigned char)s->data[start])) start++;
    while (end > start && isspace((unsigned char)s->data[end - 1])) end--;
    return xm_str_new(s->data + start, end - start);
}

XmString *xm_str_to_lower(XmString *s) {
    if (!s) xm_fatal("nil string");
    XmString *r = xm_str_new(s->data, s->byte_len);
    for (int64_t i = 0; i < r->byte_len; i++) {
        unsigned char c = (unsigned char)r->data[i];
        if (c >= 'A' && c <= 'Z') r->data[i] = (char)(c + 32);
    }
    return r;
}

XmString *xm_str_to_upper(XmString *s) {
    if (!s) xm_fatal("nil string");
    XmString *r = xm_str_new(s->data, s->byte_len);
    for (int64_t i = 0; i < r->byte_len; i++) {
        unsigned char c = (unsigned char)r->data[i];
        if (c >= 'a' && c <= 'z') r->data[i] = (char)(c - 32);
    }
    return r;
}

XmString *xm_str_replace(XmString *s, XmString *old, XmString *nw) {
    if (!s || !old || !nw) xm_fatal("nil string");
    if (old->byte_len == 0) return xm_str_new(s->data, s->byte_len);
    size_t cap = (size_t)s->byte_len * 2 + 16;
    char *buf = (char *)malloc(cap);
    if (!buf) xm_fatal("out of memory");
    size_t out = 0;
    int64_t i = 0;
    while (i < s->byte_len) {
        if (i + old->byte_len <= s->byte_len &&
            memcmp(s->data + i, old->data, (size_t)old->byte_len) == 0) {
            while (out + (size_t)nw->byte_len + 1 > cap) {
                cap *= 2;
                buf = (char *)realloc(buf, cap);
                if (!buf) xm_fatal("out of memory");
            }
            memcpy(buf + out, nw->data, (size_t)nw->byte_len);
            out += (size_t)nw->byte_len;
            i += old->byte_len;
        } else {
            if (out + 2 > cap) {
                cap *= 2;
                buf = (char *)realloc(buf, cap);
                if (!buf) xm_fatal("out of memory");
            }
            buf[out++] = s->data[i++];
        }
    }
    XmString *r = xm_str_new(buf, (int64_t)out);
    free(buf);
    return r;
}

XmString *xm_str_from_i64(int64_t v) {
    char buf[32];
    snprintf(buf, sizeof(buf), "%lld", (long long)v);
    return xm_str_cstr(buf);
}

XmString *xm_str_from_u64(uint64_t v) {
    char buf[32];
    snprintf(buf, sizeof(buf), "%llu", (unsigned long long)v);
    return xm_str_cstr(buf);
}

XmString *xm_str_from_f64(double v) {
    char buf[64];
    if (isnan(v)) return xm_str_cstr("nan");
    if (isinf(v)) return xm_str_cstr(v < 0 ? "-inf" : "inf");
    snprintf(buf, sizeof(buf), "%.15g", v);
    return xm_str_cstr(buf);
}

XmString *xm_str_from_bool(int64_t v) {
    return xm_str_cstr(v ? "true" : "false");
}

static XmString *xm_str_from_cp(int64_t cp) {
    char buf[5];
    int n = 0;
    unsigned int c = (unsigned int)cp;
    if (c < 0x80) {
        buf[0] = (char)c;
        n = 1;
    } else if (c < 0x800) {
        buf[0] = (char)(0xC0 | (c >> 6));
        buf[1] = (char)(0x80 | (c & 0x3F));
        n = 2;
    } else if (c < 0x10000) {
        buf[0] = (char)(0xE0 | (c >> 12));
        buf[1] = (char)(0x80 | ((c >> 6) & 0x3F));
        buf[2] = (char)(0x80 | (c & 0x3F));
        n = 3;
    } else {
        buf[0] = (char)(0xF0 | (c >> 18));
        buf[1] = (char)(0x80 | ((c >> 12) & 0x3F));
        buf[2] = (char)(0x80 | ((c >> 6) & 0x3F));
        buf[3] = (char)(0x80 | (c & 0x3F));
        n = 4;
    }
    return xm_str_new(buf, n);
}

XmString *xm_str_from_char(int64_t cp) {
    return xm_str_from_cp(cp);
}

int64_t xm_str_to_i64(XmString *s) {
    if (!s) xm_fatal("nil string");
    errno = 0;
    char *end = NULL;
    long long v = strtoll(s->data, &end, 10);
    if (errno != 0 || end == s->data || *end != '\0') {
        xm_fatal("invalid integer string");
    }
    return (int64_t)v;
}

uint64_t xm_str_to_u64(XmString *s) {
    if (!s) xm_fatal("nil string");
    errno = 0;
    char *end = NULL;
    unsigned long long v = strtoull(s->data, &end, 10);
    if (errno != 0 || end == s->data || *end != '\0' || s->data[0] == '-') {
        xm_fatal("invalid unsigned integer string");
    }
    return (uint64_t)v;
}

double xm_str_to_f64(XmString *s) {
    if (!s) xm_fatal("nil string");
    errno = 0;
    char *end = NULL;
    double v = strtod(s->data, &end);
    if (errno != 0 || end == s->data || *end != '\0') {
        xm_fatal("invalid float string");
    }
    return v;
}

/* ------------------------------------------------------------------ */
/* Decimal (128-bit mantissa with decimal scale)                       */
/* ------------------------------------------------------------------ */

typedef struct XmDecimal {
    XmHeader h;
    __int128 mantissa;
    int32_t scale;
} XmDecimal;

static XmTypeInfo xm_ti_decimal;

static void xm_decimal_dtor(void *p) { (void)p; }

static __int128 pow10_128(int n) {
    __int128 r = 1;
    for (int i = 0; i < n; i++) r *= 10;
    return r;
}

static void dec_normalize(XmDecimal *d) {
    if (d->mantissa == 0) { d->scale = 0; return; }
    while (d->scale > 0 && d->mantissa % 10 == 0) {
        d->mantissa /= 10;
        d->scale--;
    }
}

static XmDecimal *xm_dec_alloc(__int128 m, int32_t scale) {
    XmDecimal *d = (XmDecimal *)xm_alloc((int64_t)sizeof(XmDecimal), &xm_ti_decimal);
    d->mantissa = m;
    d->scale = scale;
    dec_normalize(d);
    return d;
}

XmDecimal *xm_dec_from_i64(int64_t v) {
    return xm_dec_alloc((__int128)v, 0);
}

XmDecimal *xm_dec_from_str(XmString *s) {
    if (!s) xm_fatal("nil decimal string");
    const char *p = s->data;
    int neg = 0;
    if (*p == '+' || *p == '-') {
        neg = (*p == '-');
        p++;
    }
    __int128 m = 0;
    int scale = 0;
    int seenDot = 0;
    int digits = 0;
    for (; *p; p++) {
        if (*p == '.') {
            if (seenDot) xm_fatal("invalid decimal string");
            seenDot = 1;
            continue;
        }
        if (*p == 'e' || *p == 'E') {
            p++;
            int eneg = 0;
            if (*p == '+' || *p == '-') { eneg = (*p == '-'); p++; }
            int exp = 0;
            while (*p >= '0' && *p <= '9') { exp = exp * 10 + (*p - '0'); p++; }
            if (*p) xm_fatal("invalid decimal string");
            scale -= eneg ? -exp : exp;
            break;
        }
        if (*p < '0' || *p > '9') xm_fatal("invalid decimal string");
        m = m * 10 + (*p - '0');
        if (seenDot) scale++;
        digits++;
    }
    (void)digits;
    if (neg) m = -m;
    if (scale < 0) {
        m *= pow10_128(-scale);
        scale = 0;
    }
    return xm_dec_alloc(m, scale);
}

XmDecimal *xm_dec_from_f64(double v) {
    char buf[64];
    snprintf(buf, sizeof(buf), "%.15g", v);
    XmString *s = xm_str_cstr(buf);
    XmDecimal *d = xm_dec_from_str(s);
    xm_release(s);
    return d;
}

static void dec_align(XmDecimal *a, XmDecimal *b, __int128 *ma, __int128 *mb, int32_t *scale) {
    if (a->scale == b->scale) {
        *ma = a->mantissa; *mb = b->mantissa; *scale = a->scale;
    } else if (a->scale < b->scale) {
        *ma = a->mantissa * pow10_128(b->scale - a->scale);
        *mb = b->mantissa;
        *scale = b->scale;
    } else {
        *ma = a->mantissa;
        *mb = b->mantissa * pow10_128(a->scale - b->scale);
        *scale = a->scale;
    }
}

XmDecimal *xm_dec_add(XmDecimal *a, XmDecimal *b) {
    __int128 ma, mb; int32_t sc;
    dec_align(a, b, &ma, &mb, &sc);
    return xm_dec_alloc(ma + mb, sc);
}
XmDecimal *xm_dec_sub(XmDecimal *a, XmDecimal *b) {
    __int128 ma, mb; int32_t sc;
    dec_align(a, b, &ma, &mb, &sc);
    return xm_dec_alloc(ma - mb, sc);
}
XmDecimal *xm_dec_mul(XmDecimal *a, XmDecimal *b) {
    return xm_dec_alloc(a->mantissa * b->mantissa, a->scale + b->scale);
}
XmDecimal *xm_dec_div(XmDecimal *a, XmDecimal *b) {
    if (b->mantissa == 0) xm_fatal("decimal division by zero");
    __int128 num = a->mantissa;
    __int128 den = b->mantissa;
    int32_t scale = a->scale - b->scale;
    int guard = 18;
    num *= pow10_128(guard);
    scale += guard;
    __int128 q = num / den;
    __int128 r = num % den;
    if (r < 0) r = -r;
    if (r * 2 >= (den < 0 ? -den : den)) {
        q += (num < 0) == (den < 0) ? 1 : -1;
    }
    return xm_dec_alloc(q, scale);
}
XmDecimal *xm_dec_mod(XmDecimal *a, XmDecimal *b) {
    if (b->mantissa == 0) xm_fatal("decimal modulo by zero");
    __int128 ma, mb; int32_t sc;
    dec_align(a, b, &ma, &mb, &sc);
    return xm_dec_alloc(ma % mb, sc);
}
int64_t xm_dec_cmp(XmDecimal *a, XmDecimal *b) {
    __int128 ma, mb; int32_t sc;
    dec_align(a, b, &ma, &mb, &sc);
    if (ma < mb) return -1;
    if (ma > mb) return 1;
    return 0;
}
int64_t xm_dec_eq(XmDecimal *a, XmDecimal *b) {
    return xm_dec_cmp(a, b) == 0;
}
XmDecimal *xm_dec_neg(XmDecimal *a) {
    return xm_dec_alloc(-a->mantissa, a->scale);
}
XmString *xm_dec_to_str(XmDecimal *d) {
    if (!d) return xm_str_cstr("nil");
    __int128 m = d->mantissa;
    int neg = m < 0;
    if (neg) m = -m;
    char digits[64];
    int n = 0;
    if (m == 0) {
        digits[n++] = '0';
    } else {
        while (m > 0) {
            digits[n++] = (char)('0' + (int)(m % 10));
            m /= 10;
        }
    }
    for (int i = 0; i < n / 2; i++) {
        char t = digits[i]; digits[i] = digits[n - 1 - i]; digits[n - 1 - i] = t;
    }
    int32_t scale = d->scale;
    char out[160];
    int pos = 0;
    if (neg) out[pos++] = '-';
    if (scale <= 0) {
        for (int i = 0; i < n; i++) out[pos++] = digits[i];
        for (int i = 0; i < -scale; i++) out[pos++] = '0';
    } else if (scale >= n) {
        out[pos++] = '0';
        out[pos++] = '.';
        for (int i = 0; i < scale - n; i++) out[pos++] = '0';
        for (int i = 0; i < n; i++) out[pos++] = digits[i];
    } else {
        int intlen = n - scale;
        for (int i = 0; i < intlen; i++) out[pos++] = digits[i];
        out[pos++] = '.';
        for (int i = intlen; i < n; i++) out[pos++] = digits[i];
    }
    out[pos] = '\0';
    return xm_str_cstr(out);
}

/* ------------------------------------------------------------------ */
/* Vectors                                                             */
/* ------------------------------------------------------------------ */

static XmTypeInfo xm_ti_vector = {"vector", 19, XM_KIND_BUILTIN, -1, NULL, 0, xm_vector_dtor, NULL, 0};
static XmTypeInfo xm_ti_array = {"array", 27, XM_KIND_BUILTIN, -1, NULL, 0, NULL, NULL, 0};

XmVector *xm_vec_new(int64_t elem_size, int64_t elem_ref) {
    XmVector *v = (XmVector *)xm_alloc((int64_t)sizeof(XmVector), &xm_ti_vector);
    v->elem_size = elem_size > 0 ? elem_size : 8;
    v->elem_ref = elem_ref ? 1 : 0;
    v->elem_tid = 0;
    return v;
}

void xm_vec_set_tid(XmVector *v, int64_t tid) {
    if (v) v->elem_tid = tid;
}

static void xm_vector_dtor(void *p) {
    XmVector *v = (XmVector *)p;
    if (v->elem_ref && v->data) {
        for (int64_t i = 0; i < v->len; i++) {
            void *e = *(void **)(v->data + i * v->elem_size);
            xm_release(e);
        }
    }
    free(v->data);
    v->data = NULL;
    v->len = v->cap = 0;
}

static void vec_reserve(XmVector *v, int64_t need) {
    if (need <= v->cap) return;
    int64_t cap = v->cap ? v->cap : 8;
    while (cap < need) cap *= 2;
    char *nd = (char *)realloc(v->data, (size_t)(cap * v->elem_size));
    if (!nd) xm_fatal("out of memory");
    v->data = nd;
    v->cap = cap;
}

void xm_vec_push(XmVector *v, const void *val) {
    if (!v) xm_fatal("nil vector");
    vec_reserve(v, v->len + 1);
    void *slot = v->data + v->len * v->elem_size;
    memcpy(slot, val, (size_t)v->elem_size);
    if (v->elem_ref) {
        void *p = *(void **)slot;
        xm_retain(p);
    }
    v->len++;
}

void *xm_vec_get(XmVector *v, int64_t idx) {
    if (!v) xm_fatal("nil vector");
    if (idx < 0 || idx >= v->len) xm_fatal("vector index out of range");
    return v->data + idx * v->elem_size;
}

void xm_vec_set(XmVector *v, int64_t idx, const void *val) {
    if (!v) xm_fatal("nil vector");
    if (idx < 0 || idx >= v->len) xm_fatal("vector index out of range");
    void *slot = v->data + idx * v->elem_size;
    if (v->elem_ref) {
        void *old = *(void **)slot;
        void *nw = *(void **)val;
        xm_retain(nw);
        *(void **)slot = nw;
        xm_release(old);
    } else {
        memcpy(slot, val, (size_t)v->elem_size);
    }
}

void xm_vec_pop(XmVector *v, void *out) {
    if (!v) xm_fatal("nil vector");
    if (v->len == 0) xm_fatal("pop from empty vector");
    v->len--;
    void *slot = v->data + v->len * v->elem_size;
    memcpy(out, slot, (size_t)v->elem_size);
    /* Ownership of a reference element is transferred to the caller. */
}

int64_t xm_vec_size(XmVector *v) {
    if (!v) xm_fatal("nil vector");
    return v->len;
}

void xm_vec_clear(XmVector *v) {
    if (!v) xm_fatal("nil vector");
    if (v->elem_ref && v->data) {
        for (int64_t i = 0; i < v->len; i++) {
            void *e = *(void **)(v->data + i * v->elem_size);
            xm_release(e);
        }
    }
    v->len = 0;
}

void xm_vec_resize(XmVector *v, int64_t n) {
    if (!v) xm_fatal("nil vector");
    if (n < 0) xm_fatal("negative vector size");
    if (n < v->len) {
        if (v->elem_ref) {
            for (int64_t i = n; i < v->len; i++) {
                void *e = *(void **)(v->data + i * v->elem_size);
                xm_release(e);
            }
        }
        v->len = n;
        return;
    }
    if (n > v->len) {
        vec_reserve(v, n);
        memset(v->data + v->len * v->elem_size, 0, (size_t)((n - v->len) * v->elem_size));
        v->len = n;
    }
}

XmVector *xm_vec_clone(XmVector *v) {
    if (!v) xm_fatal("nil vector");
    XmVector *c = xm_vec_new(v->elem_size, v->elem_ref);
    c->elem_tid = v->elem_tid;
    vec_reserve(c, v->len);
    if (v->len > 0) {
        for (int64_t i = 0; i < v->len; i++) {
            void *slot = v->data + i * v->elem_size;
            memcpy(c->data + i * c->elem_size, slot, (size_t)v->elem_size);
            if (v->elem_ref) {
                void *e = *(void **)slot;
                xm_retain(e);
            }
        }
        c->len = v->len;
    }
    return c;
}

/* Vector element comparison helpers. kind: 0 i64, 1 u64, 2 f64, 3 string, 4 identity ptr, 5 bool */
int64_t xm_vec_contains(XmVector *v, const void *val, int64_t kind) {
    if (!v) xm_fatal("nil vector");
    for (int64_t i = 0; i < v->len; i++) {
        const char *slot = v->data + i * v->elem_size;
        int eq = 0;
        switch (kind) {
            case 0: eq = *(const int64_t *)slot == *(const int64_t *)val; break;
            case 1: eq = *(const uint64_t *)slot == *(const uint64_t *)val; break;
            case 2: eq = *(const double *)slot == *(const double *)val; break;
            case 3: eq = xm_str_eq(*(XmString **)(void *)slot, *(XmString **)(void *)val); break;
            case 4: eq = *(void * const *)slot == *(void * const *)val; break;
            case 5: eq = (*(const int64_t *)slot != 0) == (*(const int64_t *)val != 0); break;
            default: eq = memcmp(slot, val, (size_t)v->elem_size) == 0; break;
        }
        if (eq) return 1;
    }
    return 0;
}

/* ------------------------------------------------------------------ */
/* Fixed arrays                                                        */
/* ------------------------------------------------------------------ */

typedef struct XmArray {
    XmHeader h;
    int64_t len;
    int64_t elem_size;
    int64_t elem_ref;
    int64_t elem_tid;
    char *data;
} XmArray;

static void xm_array_dtor(void *p) {
    XmArray *a = (XmArray *)p;
    if (a->elem_ref && a->data) {
        for (int64_t i = 0; i < a->len; i++) {
            xm_release(*(void **)(a->data + i * a->elem_size));
        }
    }
    free(a->data);
    a->data = NULL;
}

XmArray *xm_array_new(int64_t len, int64_t elem_size, int64_t elem_ref) {
    XmArray *a = (XmArray *)xm_alloc((int64_t)sizeof(XmArray), &xm_ti_array);
    a->len = len;
    a->elem_size = elem_size > 0 ? elem_size : 8;
    a->elem_ref = elem_ref ? 1 : 0;
    a->elem_tid = 0;
    a->data = (char *)calloc((size_t)(len > 0 ? len : 1), (size_t)a->elem_size);
    if (!a->data) xm_fatal("out of memory");
    return a;
}

void xm_array_set_tid(XmArray *a, int64_t tid) {
    if (a) a->elem_tid = tid;
}

void *xm_array_get(XmArray *a, int64_t idx) {
    if (!a) xm_fatal("nil array");
    if (idx < 0 || idx >= a->len) xm_fatal("array index out of range");
    return a->data + idx * a->elem_size;
}

void xm_array_set(XmArray *a, int64_t idx, const void *val) {
    if (!a) xm_fatal("nil array");
    if (idx < 0 || idx >= a->len) xm_fatal("array index out of range");
    void *slot = a->data + idx * a->elem_size;
    if (a->elem_ref) {
        void *old = *(void **)slot;
        void *nw = *(void **)val;
        xm_retain(nw);
        *(void **)slot = nw;
        xm_release(old);
    } else {
        memcpy(slot, val, (size_t)a->elem_size);
    }
}

int64_t xm_array_len(XmArray *a) {
    if (!a) xm_fatal("nil array");
    return a->len;
}

/* ------------------------------------------------------------------ */
/* Maps (linear layout with configurable key/value sizes)              */
/* ------------------------------------------------------------------ */

typedef struct XmMap {
    XmHeader h;
    int64_t len;
    int64_t cap;
    int64_t key_size;
    int64_t val_size;
    int64_t key_kind; /* 0 signed i64, 1 unsigned i64, 2 f64, 3 string, 4 identity ptr, 5 bool, 6 char */
    int64_t key_ref;
    int64_t val_ref;
    char *keys;
    char *vals;
} XmMap;

static XmTypeInfo xm_ti_map = {"map", 20, XM_KIND_BUILTIN, -1, NULL, 0, NULL, NULL, 0};

static int key_cmp(const char *a, const char *b, int64_t kind) {
    switch (kind) {
        case 0: { int64_t x = *(const int64_t *)a, y = *(const int64_t *)b; return x == y ? 0 : (x < y ? -1 : 1); }
        case 1: { uint64_t x = *(const uint64_t *)a, y = *(const uint64_t *)b; return x == y ? 0 : (x < y ? -1 : 1); }
        case 2: { double x = *(const double *)a, y = *(const double *)b; return x == y ? 0 : (x < y ? -1 : 1); }
        case 3: return xm_str_cmp(*(XmString **)(void *)a, *(XmString **)(void *)b);
        case 4: { uintptr_t x = (uintptr_t)*(void * const *)a, y = (uintptr_t)*(void * const *)b; return x == y ? 0 : (x < y ? -1 : 1); }
        case 5: { int64_t x = *(const int64_t *)a != 0, y = *(const int64_t *)b != 0; return x == y ? 0 : (x < y ? -1 : 1); }
        default: return memcmp(a, b, 8) == 0 ? 0 : 1;
    }
}

static void xm_map_dtor(void *p) {
    XmMap *m = (XmMap *)p;
    if (m->key_ref && m->keys) {
        for (int64_t i = 0; i < m->len; i++) xm_release(*(void **)(m->keys + i * m->key_size));
    }
    if (m->val_ref && m->vals) {
        for (int64_t i = 0; i < m->len; i++) xm_release(*(void **)(m->vals + i * m->val_size));
    }
    free(m->keys);
    free(m->vals);
    m->keys = NULL;
    m->vals = NULL;
}

static void map_init_ti(void) {
    xm_ti_map.dtor = xm_map_dtor;
}

XmMap *xm_map_new(int64_t key_size, int64_t val_size, int64_t key_kind, int64_t key_ref, int64_t val_ref) {
    if (!xm_ti_map.dtor) map_init_ti();
    XmMap *m = (XmMap *)xm_alloc((int64_t)sizeof(XmMap), &xm_ti_map);
    m->key_size = key_size > 0 ? key_size : 8;
    m->val_size = val_size > 0 ? val_size : 8;
    m->key_kind = key_kind;
    m->key_ref = key_ref ? 1 : 0;
    m->val_ref = val_ref ? 1 : 0;
    return m;
}

static int64_t map_find(XmMap *m, const void *key) {
    for (int64_t i = 0; i < m->len; i++) {
        if (key_cmp(m->keys + i * m->key_size, (const char *)key, m->key_kind) == 0) {
            return i;
        }
    }
    return -1;
}

static void map_reserve(XmMap *m, int64_t need) {
    if (need <= m->cap) return;
    int64_t cap = m->cap ? m->cap : 8;
    while (cap < need) cap *= 2;
    m->keys = (char *)realloc(m->keys, (size_t)(cap * m->key_size));
    m->vals = (char *)realloc(m->vals, (size_t)(cap * m->val_size));
    if (!m->keys || !m->vals) xm_fatal("out of memory");
    m->cap = cap;
}

void *xm_map_get_ptr(XmMap *m, const void *key) {
    if (!m) xm_fatal("nil map");
    int64_t idx = map_find(m, key);
    if (idx < 0) return NULL;
    return m->vals + idx * m->val_size;
}

void *xm_map_get(XmMap *m, const void *key) {
    void *v = xm_map_get_ptr(m, key);
    if (!v) xm_fatal("map key not found");
    return v;
}

void xm_map_insert(XmMap *m, const void *key, const void *val) {
    if (!m) xm_fatal("nil map");
    int64_t idx = map_find(m, key);
    if (idx >= 0) {
        char *slot = m->vals + idx * m->val_size;
        if (m->val_ref) {
            void *old = *(void **)slot;
            void *nw = *(void **)val;
            xm_retain(nw);
            *(void **)slot = nw;
            xm_release(old);
        } else {
            memcpy(slot, val, (size_t)m->val_size);
        }
        return;
    }
    map_reserve(m, m->len + 1);
    char *kslot = m->keys + m->len * m->key_size;
    char *vslot = m->vals + m->len * m->val_size;
    memcpy(kslot, key, (size_t)m->key_size);
    memcpy(vslot, val, (size_t)m->val_size);
    if (m->key_ref) xm_retain(*(void **)kslot);
    if (m->val_ref) xm_retain(*(void **)vslot);
    m->len++;
}

void xm_map_remove(XmMap *m, const void *key) {
    if (!m) xm_fatal("nil map");
    int64_t idx = map_find(m, key);
    if (idx < 0) return;
    char *kslot = m->keys + idx * m->key_size;
    char *vslot = m->vals + idx * m->val_size;
    if (m->key_ref) xm_release(*(void **)kslot);
    if (m->val_ref) xm_release(*(void **)vslot);
    int64_t tail = m->len - idx - 1;
    if (tail > 0) {
        memmove(kslot, kslot + m->key_size, (size_t)(tail * m->key_size));
        memmove(vslot, vslot + m->val_size, (size_t)(tail * m->val_size));
    }
    m->len--;
}

int64_t xm_map_contains(XmMap *m, const void *key) {
    if (!m) xm_fatal("nil map");
    return map_find(m, key) >= 0;
}

int64_t xm_map_size(XmMap *m) {
    if (!m) xm_fatal("nil map");
    return m->len;
}

void xm_map_clear(XmMap *m) {
    if (!m) xm_fatal("nil map");
    if (m->key_ref) {
        for (int64_t i = 0; i < m->len; i++) xm_release(*(void **)(m->keys + i * m->key_size));
    }
    if (m->val_ref) {
        for (int64_t i = 0; i < m->len; i++) xm_release(*(void **)(m->vals + i * m->val_size));
    }
    m->len = 0;
}

void *xm_map_key_at(XmMap *m, int64_t i) {
    if (!m) xm_fatal("nil map");
    if (i < 0 || i >= m->len) xm_fatal("map index out of range");
    return m->keys + i * m->key_size;
}

void *xm_map_val_at(XmMap *m, int64_t i) {
    if (!m) xm_fatal("nil map");
    if (i < 0 || i >= m->len) xm_fatal("map index out of range");
    return m->vals + i * m->val_size;
}

XmMap *xm_map_clone(XmMap *m) {
    if (!m) xm_fatal("nil map");
    XmMap *c = xm_map_new(m->key_size, m->val_size, m->key_kind, m->key_ref, m->val_ref);
    for (int64_t i = 0; i < m->len; i++) {
        char *k = m->keys + i * m->key_size;
        char *v = m->vals + i * m->val_size;
        xm_map_insert(c, k, v);
    }
    return c;
}

/* ------------------------------------------------------------------ */
/* Sets                                                                */
/* ------------------------------------------------------------------ */

typedef struct XmSet {
    XmHeader h;
    int64_t len;
    int64_t cap;
    int64_t elem_size;
    int64_t elem_ref;
    int64_t kind;
    char *data;
} XmSet;

static XmTypeInfo xm_ti_set = {"set", 21, XM_KIND_BUILTIN, -1, NULL, 0, NULL, NULL, 0};

static void xm_set_dtor(void *p) {
    XmSet *s = (XmSet *)p;
    if (s->elem_ref && s->data) {
        for (int64_t i = 0; i < s->len; i++) xm_release(*(void **)(s->data + i * s->elem_size));
    }
    free(s->data);
    s->data = NULL;
}

XmSet *xm_set_new(int64_t elem_size, int64_t elem_ref, int64_t kind) {
    if (!xm_ti_set.dtor) xm_ti_set.dtor = xm_set_dtor;
    XmSet *s = (XmSet *)xm_alloc((int64_t)sizeof(XmSet), &xm_ti_set);
    s->elem_size = elem_size > 0 ? elem_size : 8;
    s->elem_ref = elem_ref ? 1 : 0;
    s->kind = kind;
    return s;
}

static int64_t set_find(XmSet *s, const void *val) {
    for (int64_t i = 0; i < s->len; i++) {
        if (key_cmp(s->data + i * s->elem_size, (const char *)val, s->kind) == 0) return i;
    }
    return -1;
}

void xm_set_insert(XmSet *s, const void *val) {
    if (!s) xm_fatal("nil set");
    if (set_find(s, val) >= 0) return;
    if (s->len + 1 > s->cap) {
        int64_t cap = s->cap ? s->cap * 2 : 8;
        s->data = (char *)realloc(s->data, (size_t)(cap * s->elem_size));
        if (!s->data) xm_fatal("out of memory");
        s->cap = cap;
    }
    void *slot = s->data + s->len * s->elem_size;
    memcpy(slot, val, (size_t)s->elem_size);
    if (s->elem_ref) xm_retain(*(void **)slot);
    s->len++;
}

int64_t xm_set_contains(XmSet *s, const void *val) {
    if (!s) xm_fatal("nil set");
    return set_find(s, val) >= 0;
}

void xm_set_remove(XmSet *s, const void *val) {
    if (!s) xm_fatal("nil set");
    int64_t idx = set_find(s, val);
    if (idx < 0) return;
    void *slot = s->data + idx * s->elem_size;
    if (s->elem_ref) xm_release(*(void **)slot);
    int64_t tail = s->len - idx - 1;
    if (tail > 0) memmove(slot, (char *)slot + s->elem_size, (size_t)(tail * s->elem_size));
    s->len--;
}

int64_t xm_set_size(XmSet *s) {
    if (!s) xm_fatal("nil set");
    return s->len;
}

void xm_set_clear(XmSet *s) {
    if (!s) xm_fatal("nil set");
    if (s->elem_ref) {
        for (int64_t i = 0; i < s->len; i++) xm_release(*(void **)(s->data + i * s->elem_size));
    }
    s->len = 0;
}

void *xm_set_at(XmSet *s, int64_t i) {
    if (!s) xm_fatal("nil set");
    if (i < 0 || i >= s->len) xm_fatal("set index out of range");
    return s->data + i * s->elem_size;
}

XmSet *xm_set_clone(XmSet *s) {
    if (!s) xm_fatal("nil set");
    XmSet *c = xm_set_new(s->elem_size, s->elem_ref, s->kind);
    for (int64_t i = 0; i < s->len; i++) {
        xm_set_insert(c, s->data + i * s->elem_size);
    }
    return c;
}

/* ------------------------------------------------------------------ */
/* Optional                                                            */
/* ------------------------------------------------------------------ */

typedef struct XmOptional {
    XmHeader h;
    int64_t has;
    int64_t ref;
    char data[];
} XmOptional;

static XmTypeInfo xm_ti_optional = {"optional", 22, XM_KIND_BUILTIN, -1, NULL, 0, NULL, NULL, 0};

static void xm_optional_dtor(void *p) {
    XmOptional *o = (XmOptional *)p;
    if (o->has && o->ref) {
        xm_release(*(void **)o->data);
    }
}

void *xm_opt_new(int64_t size, int64_t ref, const void *val) {
    if (!xm_ti_optional.dtor) xm_ti_optional.dtor = xm_optional_dtor;
    if (size <= 0) size = 8;
    XmOptional *o = (XmOptional *)xm_alloc((int64_t)sizeof(XmOptional) + size, &xm_ti_optional);
    o->has = val != NULL;
    o->ref = ref ? 1 : 0;
    if (val) {
        memcpy(o->data, val, (size_t)size);
        if (o->ref) xm_retain(*(void **)o->data);
    }
    return o;
}

int64_t xm_opt_has(void *opt) {
    if (!opt) return 0;
    XmOptional *o = (XmOptional *)opt;
    return o->has ? 1 : 0;
}

void *xm_opt_data(void *opt) {
    if (!opt) xm_fatal("nil optional");
    XmOptional *o = (XmOptional *)opt;
    if (!o->has) xm_fatal("optional has no value");
    return o->data;
}

void xm_opt_require(void *opt) {
    if (!opt || !((XmOptional *)opt)->has) xm_fatal("optional has no value");
}

void *xm_opt_get_or_nil(void *opt) {
    if (!opt || !((XmOptional *)opt)->has) return NULL;
    return ((XmOptional *)opt)->data;
}

XmString *xm_enum_name(int64_t type_id, int64_t value);

/* ------------------------------------------------------------------ */
/* Unknown / boxed values                                              */
/* ------------------------------------------------------------------ */

typedef struct XmBox {
    XmHeader h;
    int64_t type_id;
    int64_t i;
    double f;
    void *obj;
    int64_t is_ref;
} XmBox;

static XmTypeInfo xm_ti_box = {"unknown", 23, XM_KIND_BUILTIN, -1, NULL, 0, NULL, NULL, 0};

static void xm_box_dtor(void *p) {
    XmBox *b = (XmBox *)p;
    if (b->is_ref && b->obj) {
        xm_release(b->obj);
        b->obj = NULL;
    }
}

static void box_init(void) {
    if (!xm_ti_box.dtor) xm_ti_box.dtor = xm_box_dtor;
}

void *xm_box_i64(int64_t type_id, int64_t v) {
    box_init();
    XmBox *b = (XmBox *)xm_alloc((int64_t)sizeof(XmBox), &xm_ti_box);
    b->type_id = type_id;
    b->i = v;
    return b;
}

void *xm_box_f64(int64_t type_id, double v) {
    box_init();
    XmBox *b = (XmBox *)xm_alloc((int64_t)sizeof(XmBox), &xm_ti_box);
    b->type_id = type_id;
    b->f = v;
    return b;
}

void *xm_box_ref(int64_t type_id, void *obj) {
    box_init();
    XmBox *b = (XmBox *)xm_alloc((int64_t)sizeof(XmBox), &xm_ti_box);
    b->type_id = type_id;
    b->obj = obj;
    b->is_ref = 1;
    if (obj) xm_retain(obj);
    return b;
}

int64_t xm_box_type_id(void *p) {
    if (!p) return XM_TYPE_NIL;
    XmBox *b = (XmBox *)p;
    return b->type_id;
}

int64_t xm_box_is(void *p, int64_t type_id) {
    if (!p) return type_id == XM_TYPE_NIL;
    return ((XmBox *)p)->type_id == type_id;
}

int64_t xm_box_get_i64(void *p, int64_t type_id) {
    if (!p) xm_fatal("unknown value is nil");
    XmBox *b = (XmBox *)p;
    if (b->type_id != type_id) xm_fatal("unknown type mismatch");
    return b->i;
}

double xm_box_get_f64(void *p, int64_t type_id) {
    if (!p) xm_fatal("unknown value is nil");
    XmBox *b = (XmBox *)p;
    if (b->type_id != type_id) xm_fatal("unknown type mismatch");
    return b->f;
}

void *xm_box_get_ref(void *p, int64_t type_id) {
    if (!p) return NULL;
    XmBox *b = (XmBox *)p;
    if (b->type_id == XM_TYPE_NIL) return NULL;
    if (b->type_id != type_id && type_id != XM_TYPE_UNKNOWN) xm_fatal("unknown type mismatch");
    return b->obj;
}

int64_t xm_box_truthy(void *p) {
    if (!p) return 0;
    XmBox *b = (XmBox *)p;
    switch (b->type_id) {
        case XM_TYPE_BOOL: return b->i != 0;
        case XM_TYPE_I8: case XM_TYPE_I16: case XM_TYPE_I32: case XM_TYPE_I64:
        case XM_TYPE_I128: case XM_TYPE_U8: case XM_TYPE_U16: case XM_TYPE_U32:
        case XM_TYPE_U64: case XM_TYPE_U128: case XM_TYPE_BYTE: case XM_TYPE_CHAR:
            return 0; /* numeric values are not truthy in xmcpp */
        default: return b->obj || b->i || b->f != 0.0 || b->type_id == XM_TYPE_F64;
    }
}

/* ------------------------------------------------------------------ */
/* Printing                                                            */
/* ------------------------------------------------------------------ */

static XmTypeInfo *xm_type_by_id(int64_t id);

static int xm_repl_muted = 0;

void xm_repl_set_mute(int64_t mute) {
    xm_repl_muted = mute ? 1 : 0;
}

int64_t xm_repl_mute_guard(void) {
    xm_repl_muted = 1;
    return 0;
}

/* Print a string as a quoted, escaped REPL result (e.g. "hello\nworld"). */
void xm_repl_print_quoted(XmString *s) {
    if (xm_repl_muted) return;
    FILE *f = stdout;
    if (!s) {
        fputs("nil\n", f);
        fflush(f);
        return;
    }
    fputc('"', f);
    if (s->data) {
        for (int64_t i = 0; i < s->byte_len; i++) {
            unsigned char c = (unsigned char)s->data[i];
            switch (c) {
                case '"': fputs("\\\"", f); break;
                case '\\': fputs("\\\\", f); break;
                case '\n': fputs("\\n", f); break;
                case '\r': fputs("\\r", f); break;
                case '\t': fputs("\\t", f); break;
                case '\b': fputs("\\b", f); break;
                case '\f': fputs("\\f", f); break;
                default:
                    if (c < 0x20 || c == 0x7f) fprintf(f, "\\x%02x", c);
                    else fputc((int)c, f);
                    break;
            }
        }
    }
    fputc('"', f);
    fputc('\n', f);
    fflush(f);
}

static void write_all(FILE *f, const char *data, size_t len) {
    if (xm_repl_muted) return;
    if (len == 0) return;
    if (fwrite(data, 1, len, f) != len) {
        /* ignore */
    }
}

XmString *xm_obj_to_string(void *obj) {
    if (!obj) return xm_str_cstr("nil");
    XmTypeInfo *ti = xm_ti_of(obj);
    void *fn = xm_lookup_method(obj, XM_METHOD_TO_STRING);
    if (fn) {
        typedef void *(*ToStringFn)(void *);
        ToStringFn f = (ToStringFn)fn;
        void *res = f(obj);
        if (res) {
            return (XmString *)res;
        }
    }
    const char *name = ti && ti->name ? ti->name : "object";
    return xm_str_cstr(name);
}

void xm_print_str(XmString *s, int64_t to_err) {
    FILE *f = to_err ? stderr : stdout;
    if (!s) {
        write_all(f, "nil", 3);
        return;
    }
    write_all(f, s->data, (size_t)s->byte_len);
}

void xm_print_i64(int64_t v, int64_t to_err) {
    char buf[32];
    int n = snprintf(buf, sizeof(buf), "%lld", (long long)v);
    write_all(to_err ? stderr : stdout, buf, (size_t)n);
}

void xm_print_ptr(void *p, int64_t to_err) {
    if (xm_repl_muted) return;
    FILE *f = to_err ? stderr : stdout;
    if (!p) {
        write_all(f, "nil", 3);
        return;
    }
    char buf[32];
    int n = snprintf(buf, sizeof(buf), "%p", p);
    write_all(f, buf, (size_t)n);
}

void xm_print_u64(uint64_t v, int64_t to_err) {
    char buf[32];
    int n = snprintf(buf, sizeof(buf), "%llu", (unsigned long long)v);
    write_all(to_err ? stderr : stdout, buf, (size_t)n);
}

void xm_print_f64(double v, int64_t to_err) {
    char buf[64];
    int n;
    if (isnan(v)) n = snprintf(buf, sizeof(buf), "nan");
    else if (isinf(v)) n = snprintf(buf, sizeof(buf), "%s", v < 0 ? "-inf" : "inf");
    else n = snprintf(buf, sizeof(buf), "%.15g", v);
    write_all(to_err ? stderr : stdout, buf, (size_t)n);
}

void xm_print_bool(int64_t v, int64_t to_err) {
    if (v) write_all(to_err ? stderr : stdout, "true", 4);
    else write_all(to_err ? stderr : stdout, "false", 5);
}

void xm_print_char(int64_t cp, int64_t to_err) {
    char buf[5];
    int n = 0;
    unsigned int c = (unsigned int)cp;
    if (c < 0x80) { buf[0] = (char)c; n = 1; }
    else if (c < 0x800) { buf[0] = (char)(0xC0 | (c >> 6)); buf[1] = (char)(0x80 | (c & 0x3F)); n = 2; }
    else if (c < 0x10000) { buf[0] = (char)(0xE0 | (c >> 12)); buf[1] = (char)(0x80 | ((c >> 6) & 0x3F)); buf[2] = (char)(0x80 | (c & 0x3F)); n = 3; }
    else { buf[0] = (char)(0xF0 | (c >> 18)); buf[1] = (char)(0x80 | ((c >> 12) & 0x3F)); buf[2] = (char)(0x80 | ((c >> 6) & 0x3F)); buf[3] = (char)(0x80 | (c & 0x3F)); n = 4; }
    write_all(to_err ? stderr : stdout, buf, (size_t)n);
}

void xm_print_obj(void *obj, int64_t to_err) {
    XmString *s = xm_obj_to_string(obj);
    xm_print_str(s, to_err);
    xm_release(s);
}

void xm_print_dec(XmDecimal *d, int64_t to_err) {
    XmString *s = xm_dec_to_str(d);
    xm_print_str(s, to_err);
    xm_release(s);
}

void xm_box_to_string_print(XmBox *b, int64_t to_err) {
    if (!b) {
        write_all(to_err ? stderr : stdout, "nil", 3);
        return;
    }
    switch (b->type_id) {
        case XM_TYPE_BOOL: xm_print_bool(b->i, to_err); break;
        case XM_TYPE_F64: xm_print_f64(b->f, to_err); break;
        case XM_TYPE_CHAR: xm_print_char(b->i, to_err); break;
        case XM_TYPE_I8: case XM_TYPE_I16: case XM_TYPE_I32: case XM_TYPE_I64: case XM_TYPE_I128:
            xm_print_i64(b->i, to_err); break;
        case XM_TYPE_U8: case XM_TYPE_U16: case XM_TYPE_U32: case XM_TYPE_U64: case XM_TYPE_U128:
        case XM_TYPE_BYTE:
            xm_print_u64((uint64_t)b->i, to_err); break;
        case XM_TYPE_POINTER:
            xm_print_ptr(b->obj, to_err); break;
        case XM_TYPE_STRING:
        case XM_TYPE_DECIMAL:
        default:
		if (b->type_id >= XM_TYPE_USER_BASE && !b->obj) {
			XmTypeInfo *bti = xm_type_by_id(b->type_id);
			if (bti && bti->kind == XM_KIND_ENUM) {
				XmString *s = xm_enum_name(b->type_id, b->i);
				if (s) {
					if (s->data && s->byte_len > 0) {
						xm_print_str(s, to_err);
					}
					xm_release(s);
					break;
				}
			}
		}
            if (b->obj) {
                XmTypeInfo *ti = xm_ti_of(b->obj);
                if (ti == &xm_ti_string) {
                    xm_print_str((XmString *)b->obj, to_err);
                } else if (ti == &xm_ti_decimal) {
                    xm_print_dec((XmDecimal *)b->obj, to_err);
                } else {
                    xm_print_obj(b->obj, to_err);
                }
            } else {
                write_all(to_err ? stderr : stdout, "nil", 3);
            }
            break;
    }
}

XmString *xm_box_to_string(XmBox *b) {
    if (!b) return xm_str_cstr("nil");
    switch (b->type_id) {
        case XM_TYPE_BOOL: return xm_str_from_bool(b->i);
        case XM_TYPE_F64: return xm_str_from_f64(b->f);
        case XM_TYPE_CHAR: return xm_str_from_char(b->i);
        case XM_TYPE_I8: case XM_TYPE_I16: case XM_TYPE_I32: case XM_TYPE_I64: case XM_TYPE_I128:
            return xm_str_from_i64(b->i);
        case XM_TYPE_U8: case XM_TYPE_U16: case XM_TYPE_U32: case XM_TYPE_U64: case XM_TYPE_U128:
        case XM_TYPE_BYTE:
            return xm_str_from_u64((uint64_t)b->i);
        case XM_TYPE_POINTER: {
            if (!b->obj) return xm_str_cstr("nil");
            char buf[32];
            snprintf(buf, sizeof(buf), "%p", b->obj);
            return xm_str_cstr(buf);
        }
        default:
			if (b->type_id >= XM_TYPE_USER_BASE && !b->obj) {
				XmTypeInfo *bti = xm_type_by_id(b->type_id);
				if (bti && bti->kind == XM_KIND_ENUM) {
					XmString *s = xm_enum_name(b->type_id, b->i);
					if (s && s->byte_len > 0) return s;
					if (s) xm_release(s);
				}
			}
            if (b->obj) {
                XmTypeInfo *ti = xm_ti_of(b->obj);
                if (ti == &xm_ti_string) {
                    xm_retain(b->obj);
                    return (XmString *)b->obj;
                }
                if (ti == &xm_ti_decimal) return xm_dec_to_str((XmDecimal *)b->obj);
                return xm_obj_to_string(b->obj);
            }
            return xm_str_cstr("nil");
    }
}

void xm_print_nl(int64_t to_err) {
    if (xm_repl_muted) return;
    FILE *f = to_err ? stderr : stdout;
    fputc('\n', f);
    if (to_err) fflush(f);
}

void xm_flush(int64_t fd) {
    if (fd == 2) fflush(stderr);
    else fflush(stdout);
}

/* ------------------------------------------------------------------ */
/* Errors                                                              */
/* ------------------------------------------------------------------ */

typedef struct XmErrorObj {
    XmHeader h;
    int64_t code_v;
    XmString *msg;
} XmErrorObj;

static void *errcode_impl(void *self) {
    return (void *)(intptr_t)((XmErrorObj *)self)->code_v;
}

static void *errmsg_impl(void *self) {
    XmErrorObj *e = (XmErrorObj *)self;
    if (e->msg) xm_retain(e->msg);
    return e->msg;
}

static void *errstr_impl(void *self) {
    return errmsg_impl(self);
}

static void xm_error_dtor(void *p) {
    XmErrorObj *e = (XmErrorObj *)p;
    if (e->msg) xm_release(e->msg);
    e->msg = NULL;
}

static XmMethodEntry xm_error_methods[] = {
    {XM_METHOD_CODE, (void *)errcode_impl},
    {XM_METHOD_MESSAGE, (void *)errmsg_impl},
    {XM_METHOD_TO_STRING, (void *)errstr_impl},
};

static XmTypeInfo xm_ti_error_obj = {
    "Error", XM_TYPE_USER_BASE, XM_KIND_ERROR, -1, NULL, 0, xm_error_dtor, xm_error_methods, 3
};

static XmTypeInfo xm_ti_ioerror_obj = {
    "IoError", XM_TYPE_USER_BASE + 1, XM_KIND_ERROR, -1, NULL, 0, xm_error_dtor, xm_error_methods, 3
};

void *xm_error_new(int64_t code, XmString *msg) {
    XmErrorObj *e = (XmErrorObj *)xm_alloc((int64_t)sizeof(XmErrorObj), &xm_ti_error_obj);
    e->code_v = code;
    e->msg = msg;
    if (msg) xm_retain(msg);
    return e;
}

void *xm_ioerror_new(int64_t code, XmString *msg) {
    XmErrorObj *e = (XmErrorObj *)xm_alloc((int64_t)sizeof(XmErrorObj), &xm_ti_ioerror_obj);
    e->code_v = code;
    e->msg = msg;
    if (msg) xm_retain(msg);
    return e;
}

/* ------------------------------------------------------------------ */
/* Closures                                                            */
/* ------------------------------------------------------------------ */

typedef struct XmClosure {
    XmHeader h;
    void *fn;
    void *env;
    void (*env_dtor)(void *);
} XmClosure;

static XmTypeInfo xm_ti_closure = {"closure", 24, XM_KIND_BUILTIN, -1, NULL, 0, NULL, NULL, 0};

static void xm_closure_dtor(void *p) {
    XmClosure *c = (XmClosure *)p;
    if (c->env && c->env_dtor) {
        c->env_dtor(c->env);
    }
    free(c->env);
    c->env = NULL;
}

void *xm_closure_new(void *fn, void *env, void *env_dtor) {
    if (!xm_ti_closure.dtor) xm_ti_closure.dtor = xm_closure_dtor;
    XmClosure *c = (XmClosure *)xm_alloc((int64_t)sizeof(XmClosure), &xm_ti_closure);
    c->fn = fn;
    c->env = env;
    c->env_dtor = env_dtor;
    return c;
}

/* ------------------------------------------------------------------ */
/* Exceptions (setjmp/longjmp)                                         */
/* ------------------------------------------------------------------ */

typedef struct XmTryFrame {
    struct XmTryFrame *prev;
    void *buf;
} XmTryFrame;

static _Thread_local XmTryFrame *xm_try_top = NULL;
static _Thread_local void *xm_current_exception = NULL;

void xm_try_enter(void *buf) {
    XmTryFrame *f = (XmTryFrame *)malloc(sizeof(XmTryFrame));
    if (!f) xm_fatal("out of memory");
    f->prev = xm_try_top;
    f->buf = buf;
    xm_try_top = f;
}

void xm_try_leave(void) {
    if (!xm_try_top) {
        xm_fatal("try stack underflow");
    }
    XmTryFrame *f = xm_try_top;
    xm_try_top = f->prev;
    free(f);
}

void xm_throw(void *exc) {
    xm_current_exception = exc;
    if (!xm_try_top) {
        XmString *s = xm_obj_to_string(exc);
        fprintf(stderr, "uncaught exception: ");
        if (s) {
            fwrite(s->data, 1, (size_t)s->byte_len, stderr);
        }
        fprintf(stderr, "\n");
        fflush(stderr);
        exit(1);
    }
    longjmp(*(jmp_buf *)xm_try_top->buf, 1);
}

void *xm_exc_current(void) {
    return xm_current_exception;
}

int64_t xm_exc_is_error(void *exc) {
    return xm_obj_implements_error(exc);
}

/* ------------------------------------------------------------------ */
/* Promises (synchronous execution model for v1)                       */
/* ------------------------------------------------------------------ */

typedef struct XmPromise {
    XmHeader h;
    int64_t state; /* 0 pending, 1 fulfilled, 2 rejected */
    XmBox *value;
    XmBox *error;
    void *waiters;
} XmPromise;

void xm_sched_init(void);
void xm_sched_drain(void);
void xm_fiber_spawn(void *thunk, void *promise, void *pack);
void xm_fiber_yield(void);
void xm_promise_wait(void *p);
void xm_promise_wake(void *p);
void xm_sched_lock(void);
void xm_sched_unlock(void);

static XmTypeInfo xm_ti_promise = {"Promise", 25, XM_KIND_BUILTIN, -1, NULL, 0, NULL, NULL, 0};

static void xm_promise_dtor(void *p) {
    XmPromise *pr = (XmPromise *)p;
    if (pr->value) xm_release(pr->value);
    if (pr->error) xm_release(pr->error);
    pr->value = pr->error = NULL;
}

void *xm_promise_pending(void) {
    if (!xm_ti_promise.dtor) xm_ti_promise.dtor = xm_promise_dtor;
    XmPromise *p = (XmPromise *)xm_alloc((int64_t)sizeof(XmPromise), &xm_ti_promise);
    p->state = 0;
    p->value = NULL;
    p->error = NULL;
    p->waiters = NULL;
    return p;
}

void *xm_promise_resolve(void *box) {
    if (!xm_ti_promise.dtor) xm_ti_promise.dtor = xm_promise_dtor;
    XmPromise *p = (XmPromise *)xm_alloc((int64_t)sizeof(XmPromise), &xm_ti_promise);
    p->state = 1;
    p->value = (XmBox *)box;
    p->error = NULL;
    p->waiters = NULL;
    if (box) xm_retain(box);
    return p;
}

void xm_promise_complete_from(void *dst, void *src) {
    if (!dst || !src) return;
    XmPromise *d = (XmPromise *)dst;
    XmPromise *s = (XmPromise *)src;
    xm_sched_lock();
    if (d->value) xm_release(d->value);
    if (d->error) xm_release(d->error);
    d->state = s->state;
    d->value = s->value;
    d->error = s->error;
    if (d->value) xm_retain(d->value);
    if (d->error) xm_retain(d->error);
    xm_sched_unlock();
    xm_promise_wake(dst);
}

void *xm_promise_reject(void *box) {
    if (!xm_ti_promise.dtor) xm_ti_promise.dtor = xm_promise_dtor;
    XmPromise *p = (XmPromise *)xm_alloc((int64_t)sizeof(XmPromise), &xm_ti_promise);
    p->state = 2;
    p->value = NULL;
    p->error = (XmBox *)box;
    p->waiters = NULL;
    if (box) xm_retain(box);
    return p;
}

void *xm_promise_await(void *promise) {
    if (!promise) xm_fatal("await nil promise");
    xm_promise_wait(promise);
    XmPromise *p = (XmPromise *)promise;
    if (p->state == 2) {
        void *exc = NULL;
        if (p->error && p->error->obj) exc = p->error->obj;
        if (exc) xm_throw(exc);
        xm_fatal("promise rejected");
    }
    if (p->value) {
        xm_retain(p->value);
        return p->value;
    }
    return NULL;
}

int64_t xm_promise_state(void *promise) {
    if (!promise) return 2;
    return ((XmPromise *)promise)->state;
}

void *xm_promise_value_box(void *promise) {
    if (!promise) return NULL;
    return ((XmPromise *)promise)->value;
}

void *xm_promise_error_box(void *promise) {
    if (!promise) return NULL;
    return ((XmPromise *)promise)->error;
}

void *xm_promise_all(void *vec) {
    if (!vec) return xm_promise_resolve(NULL);
    XmVector *in = (XmVector *)vec;
    int64_t n = xm_vec_size(in);
    XmVector *out = xm_vec_new(8, 1);
    out->elem_tid = 18;
    for (int64_t i = 0; i < n; i++) {
        void *slot = xm_vec_get(in, i);
        void *p = slot ? *(void **)slot : NULL;
        xm_promise_wait(p);
        XmPromise *pr = (XmPromise *)p;
        if (!pr || pr->state == 2) {
            void *err = pr ? (void *)pr->error : NULL;
            xm_release(out);
            return xm_promise_reject(err);
        }
        void *box = pr->value;
        xm_vec_push(out, &box);
    }
    void *boxed = xm_box_ref(19, out);
    void *res = xm_promise_resolve(boxed);
    xm_release(boxed);
    xm_release(out);
    return res;
}

/* ------------------------------------------------------------------ */
/* Type registry and type checks                                       */
/* ------------------------------------------------------------------ */

static XmTypeInfo **xm_typereg = NULL;
static int64_t xm_typereg_len = 0;
static int64_t xm_typereg_cap = 0;

void xm_register_type(XmTypeInfo *ti) {
    if (!ti) return;
    int64_t idx = ti->type_id >= 0 ? ti->type_id : 0;
    if (idx >= xm_typereg_cap) {
        int64_t ncap = xm_typereg_cap ? xm_typereg_cap : 256;
        while (ncap <= idx) ncap *= 2;
        xm_typereg = (XmTypeInfo **)realloc(xm_typereg, (size_t)ncap * sizeof(XmTypeInfo *));
        if (!xm_typereg) xm_fatal("out of memory");
        for (int64_t i = xm_typereg_cap; i < ncap; i++) xm_typereg[i] = NULL;
        xm_typereg_cap = ncap;
    }
    if (idx >= xm_typereg_len) xm_typereg_len = idx + 1;
    xm_typereg[idx] = ti;
}

static XmTypeInfo *xm_type_by_id(int64_t id) {
    if (id < 0 || id >= xm_typereg_len) return NULL;
    return xm_typereg[id];
}

int64_t xm_obj_type_id(void *p) {
    XmTypeInfo *ti = xm_ti_of(p);
    return ti ? ti->type_id : 0;
}

int64_t xm_type_is(void *p, int64_t target_id) {
    if (!p) return target_id == XM_TYPE_NIL;
    XmTypeInfo *ti = xm_ti_of(p);
    if (!ti) return 0;
    if (ti->type_id == target_id) return 1;
    /* Walk parent chain. */
    XmTypeInfo *cur = ti;
    while (cur) {
        if (cur->type_id == target_id) return 1;
        for (int64_t i = 0; i < cur->iface_count; i++) {
            if (cur->ifaces[i] == target_id) return 1;
        }
        if (cur->parent_id < 0) break;
        XmTypeInfo *par = xm_type_by_id(cur->parent_id);
        if (!par || par == cur) break;
        cur = par;
    }
    return 0;
}

void xm_register_builtin_types(void) {
    xm_register_type(&xm_ti_string);
    xm_register_type(&xm_ti_decimal);
    xm_register_type(&xm_ti_vector);
    xm_register_type(&xm_ti_array);
    xm_register_type(&xm_ti_map);
    xm_register_type(&xm_ti_set);
    xm_register_type(&xm_ti_optional);
    xm_register_type(&xm_ti_box);
    xm_register_type(&xm_ti_closure);
    xm_register_type(&xm_ti_promise);
    xm_register_type(&xm_ti_error_obj);
    xm_register_type(&xm_ti_ioerror_obj);
}

/* ------------------------------------------------------------------ */
/* Runtime shims used by langlib/internal/syscall*.xmcpp               */
/* ------------------------------------------------------------------ */

int64_t runtime_stdin_fd(void) { return 0; }
int64_t runtime_stdout_fd(void) { return 1; }
int64_t runtime_stderr_fd(void) { return 2; }

XmString *runtime_stdin_name(void) { return xm_str_cstr("/dev/stdin"); }
XmString *runtime_stdout_name(void) { return xm_str_cstr("/dev/stdout"); }
XmString *runtime_stderr_name(void) { return xm_str_cstr("/dev/stderr"); }

int64_t runtime_write(int64_t fd, XmString *data, int64_t offset) {
    if (!data) return -22;
    if (xm_repl_muted && (fd == 1 || fd == 2)) return data->byte_len;
    if (offset < 0) return -22;
    int64_t len = data->byte_len;
    if (offset > len) return -22;
    int64_t total = 0;
    while (offset + total < len) {
        ssize_t n = write((int)fd, data->data + offset + total, (size_t)(len - offset - total));
        if (n < 0) {
            if (errno == EINTR) continue;
            return -errno;
        }
        total += n;
    }
    return total;
}

static _Thread_local int64_t xm_io_errno = 0;

int64_t runtime_io_error(void) { return xm_io_errno; }

XmString *runtime_read_text(int64_t fd, int64_t max_bytes) {
    if (max_bytes <= 0) return xm_str_new("", 0);
    char *buf = (char *)malloc((size_t)max_bytes);
    if (!buf) xm_fatal("out of memory");
    ssize_t n;
    for (;;) {
        n = read((int)fd, buf, (size_t)max_bytes);
        if (n >= 0) break;
        if (errno == EINTR) continue;
        xm_io_errno = errno;
        free(buf);
        return xm_str_new("", 0);
    }
    XmString *s = xm_str_new(buf, (int64_t)n);
    free(buf);
    return s;
}

int64_t runtime_isatty(int64_t fd) {
    return isatty((int)fd) ? 1 : 0;
}

void runtime_exit(int64_t code) {
    exit((int)code);
}

int64_t runtime_open(XmString *path, XmString *mode) {
    if (!path || !path->data) return -22;
    const char *m = (mode && mode->data) ? mode->data : "r";
    int flags = O_RDONLY;
    if (strcmp(m, "w") == 0 || strcmp(m, "write") == 0) {
        flags = O_WRONLY | O_CREAT | O_TRUNC;
    } else if (strcmp(m, "a") == 0 || strcmp(m, "append") == 0) {
        flags = O_WRONLY | O_CREAT | O_APPEND;
    } else if (strcmp(m, "r+") == 0) {
        flags = O_RDWR;
    } else if (strcmp(m, "w+") == 0) {
        flags = O_RDWR | O_CREAT | O_TRUNC;
    }
    int fd = open(path->data, flags, 0644);
    if (fd < 0) return -errno;
    return fd;
}

int64_t runtime_close(int64_t fd) {
    if (fd < 0) return -9;
    if (close((int)fd) != 0) return -errno;
    return 0;
}

XmString *runtime_read_all(int64_t fd) {
    xm_io_errno = 0;
    if (fd < 0) {
        xm_io_errno = 9;
        return xm_str_new("", 0);
    }
    size_t cap = 4096, len = 0;
    char *buf = (char *)malloc(cap);
    if (!buf) xm_fatal("out of memory");
    for (;;) {
        if (len + 1024 > cap) {
            cap *= 2;
            char *nb = (char *)realloc(buf, cap);
            if (!nb) xm_fatal("out of memory");
            buf = nb;
        }
        ssize_t n = read((int)fd, buf + len, 1024);
        if (n < 0) {
            if (errno == EINTR) continue;
            xm_io_errno = errno;
            free(buf);
            return xm_str_new("", 0);
        }
        if (n == 0) break;
        len += (size_t)n;
    }
    XmString *s = xm_str_new(buf, (int64_t)len);
    free(buf);
    return s;
}

int64_t runtime_write_all(int64_t fd, XmString *data) {
    if (!data) return -22;
    return runtime_write(fd, data, 0);
}

int64_t runtime_exists(XmString *path) {
    if (!path || !path->data) return 0;
    return access(path->data, F_OK) == 0 ? 1 : 0;
}

double runtime_sqrt(double x) { return sqrt(x); }
double runtime_pow(double x, double y) { return pow(x, y); }
double runtime_sin(double x) { return sin(x); }
double runtime_cos(double x) { return cos(x); }
double runtime_tan(double x) { return tan(x); }
double runtime_floor(double x) { return floor(x); }
double runtime_ceil(double x) { return ceil(x); }
double runtime_round(double x) { return round(x); }
double runtime_fabs(double x) { return fabs(x); }

extern int64_t xm_rt_argc;
extern char **xm_rt_argv;
extern XmVector *xm_vec_new(int64_t elem_size, int64_t elem_ref);
extern void xm_vec_push(XmVector *v, const void *val);

XmVector *sys_args(void) {
    XmVector *v = xm_vec_new((int64_t)sizeof(void *), 1);
    for (int64_t i = 0; i < xm_rt_argc; i++) {
        XmString *s = xm_str_cstr(xm_rt_argv[i]);
        xm_vec_push(v, &s);
        xm_release(s);
    }
    return v;
}

/* ------------------------------------------------------------------ */
/* Standard IO and environment                                         */
/* ------------------------------------------------------------------ */

XmString *xm_stdin_read_line_opt(void) {
    static char *line = NULL;
    static size_t cap = 0;
    ssize_t n = getline(&line, &cap, stdin);
    if (n < 0) {
        return NULL;
    }
    while (n > 0 && (line[n - 1] == '\n' || line[n - 1] == '\r')) {
        line[n - 1] = '\0';
        n--;
    }
    return xm_str_new(line, (int64_t)n);
}

XmString *xm_stdin_read_line(void) {
    XmString *s = xm_stdin_read_line_opt();
    if (!s) return xm_str_new("", 0);
    return s;
}

#ifndef XMCPP_RUNTIME_HAS_SYSCALL
int64_t xm_isatty(int64_t fd) {
    return isatty((int)fd) ? 1 : 0;
}

void xm_exit(int64_t code) {
    exit((int)code);
}
#endif

int64_t xm_args_count(void) {
    return 0;
}

extern int xm_argc;
extern char **xm_argv;
int64_t xm_rt_argc = 0;
char **xm_rt_argv = NULL;

int64_t xm_proc_arg_count(void) {
    return xm_rt_argc;
}

XmString *xm_proc_arg_get(int64_t i) {
    if (i < 0 || i >= xm_rt_argc) return xm_str_new("", 0);
    return xm_str_cstr(xm_rt_argv[i]);
}

void xm_console_clear(void) {
    if (isatty(1)) {
        fputs("\x1b[2J\x1b[H", stdout);
        fflush(stdout);
    }
}

void xm_init_runtime(int64_t argc, char **argv) {
    xm_rt_argc = argc;
    xm_rt_argv = argv;
}

void *xm_builtin_console_dummy(void) {
    static int dummy = 1;
    return &dummy;
}


/* ------------------------------------------------------------------ */
/* Typed convenience helpers used by generated LLVM IR                 */
/* ------------------------------------------------------------------ */

void xm_init_runtime_v2(int64_t argc, char **argv) {
    static int inited = 0;
    (void)argc; (void)argv;
    if (!inited) {
        inited = 1;
        xm_register_builtin_types();
        xm_sched_init();
    }
}

int64_t xm_vec_get_i64(XmVector *v, int64_t idx) {
    void *slot = xm_vec_get(v, idx);
    return *(int64_t *)slot;
}
void xm_vec_set_i64(XmVector *v, int64_t idx, int64_t val) { xm_vec_set(v, idx, &val); }
double xm_vec_get_f64(XmVector *v, int64_t idx) {
    void *slot = xm_vec_get(v, idx);
    return *(double *)slot;
}
void xm_vec_set_f64(XmVector *v, int64_t idx, double val) { xm_vec_set(v, idx, &val); }
void *xm_vec_get_ref(XmVector *v, int64_t idx) {
    void *slot = xm_vec_get(v, idx);
    return *(void **)slot;
}
void xm_vec_set_ref(XmVector *v, int64_t idx, void *val) { xm_vec_set(v, idx, &val); }
void xm_vec_push_i64(XmVector *v, int64_t val) { xm_vec_push(v, &val); }
void xm_vec_push_f64(XmVector *v, double val) { xm_vec_push(v, &val); }
void xm_vec_push_ref(XmVector *v, void *val) { xm_vec_push(v, &val); }
int64_t xm_vec_pop_i64(XmVector *v) {
    int64_t out = 0;
    xm_vec_pop(v, &out);
    return out;
}
double xm_vec_pop_f64(XmVector *v) {
    double out = 0;
    xm_vec_pop(v, &out);
    return out;
}
void *xm_vec_pop_ref(XmVector *v) {
    void *out = NULL;
    xm_vec_pop(v, &out);
    return out;
}

int64_t xm_array_get_i64(XmArray *a, int64_t idx) {
    void *slot = xm_array_get(a, idx);
    return *(int64_t *)slot;
}
void xm_array_set_i64(XmArray *a, int64_t idx, int64_t val) { xm_array_set(a, idx, &val); }
double xm_array_get_f64(XmArray *a, int64_t idx) {
    void *slot = xm_array_get(a, idx);
    return *(double *)slot;
}
void xm_array_set_f64(XmArray *a, int64_t idx, double val) { xm_array_set(a, idx, &val); }
void *xm_array_get_ref(XmArray *a, int64_t idx) {
    void *slot = xm_array_get(a, idx);
    return *(void **)slot;
}
void xm_array_set_ref(XmArray *a, int64_t idx, void *val) { xm_array_set(a, idx, &val); }
int64_t xm_array_len_i64(XmArray *a) { return xm_array_len(a); }

/* map helpers (elem size 8) */
int64_t xm_map_get_i64(XmMap *m, const void *key) {
    void *v = xm_map_get(m, key);
    return *(int64_t *)v;
}
void xm_map_insert_i64(XmMap *m, const void *key, int64_t val) { xm_map_insert(m, key, &val); }
void *xm_map_get_ref(XmMap *m, const void *key) {
    void *v = xm_map_get(m, key);
    return *(void **)v;
}
void xm_map_insert_ref(XmMap *m, const void *key, void *val) { xm_map_insert(m, key, &val); }
double xm_map_get_f64(XmMap *m, const void *key) {
    void *v = xm_map_get(m, key);
    return *(double *)v;
}
void xm_map_insert_f64(XmMap *m, const void *key, double val) { xm_map_insert(m, key, &val); }
void *xm_map_get_opt_ref(XmMap *m, const void *key) {
    void *v = xm_map_get_ptr(m, key);
    if (!v) return NULL;
    void *val = *(void **)v;
    return xm_opt_new((int64_t)sizeof(void *), 1, &val);
}
void *xm_map_get_opt_i64(XmMap *m, const void *key) {
    void *v = xm_map_get_ptr(m, key);
    if (!v) return NULL;
    int64_t val = *(int64_t *)v;
    return xm_opt_new((int64_t)sizeof(int64_t), 0, &val);
}
void *xm_map_get_opt_f64(XmMap *m, const void *key) {
    void *v = xm_map_get_ptr(m, key);
    if (!v) return NULL;
    double val = *(double *)v;
    return xm_opt_new((int64_t)sizeof(double), 0, &val);
}

/* set helpers */
void xm_set_insert_i64(XmSet *s, int64_t val) { xm_set_insert(s, &val); }
void xm_set_insert_ref(XmSet *s, void *val) { xm_set_insert(s, &val); }
int64_t xm_set_contains_i64(XmSet *s, int64_t val) { return xm_set_contains(s, &val); }
int64_t xm_set_contains_ref(XmSet *s, void *val) { return xm_set_contains(s, &val); }
void xm_set_remove_i64(XmSet *s, int64_t val) { xm_set_remove(s, &val); }
void xm_set_remove_ref(XmSet *s, void *val) { xm_set_remove(s, &val); }
int64_t xm_set_at_i64(XmSet *s, int64_t i) { return *(int64_t *)xm_set_at(s, i); }
void *xm_set_at_ref(XmSet *s, int64_t i) { return *(void **)xm_set_at(s, i); }

/* optional helpers */
void *xm_opt_wrap_i64(int64_t v) { return xm_opt_new((int64_t)sizeof(int64_t), 0, &v); }
void *xm_opt_wrap_f64(double v) { return xm_opt_new((int64_t)sizeof(double), 0, &v); }
void *xm_opt_wrap_ref(void *v) {
    if (!v) return NULL;
    return xm_opt_new((int64_t)sizeof(void *), 1, &v);
}
int64_t xm_opt_unwrap_i64(void *o) { return *(int64_t *)xm_opt_data(o); }
double xm_opt_unwrap_f64(void *o) { return *(double *)xm_opt_data(o); }
void *xm_opt_unwrap_ref(void *o) { return *(void **)xm_opt_data(o); }
void *xm_opt_get_or(void *o, void *def) {
    if (!o || !((XmOptional *)o)->has) return def;
    return *(void **)xm_opt_data(o);
}
int64_t xm_opt_get_or_i64(void *o, int64_t def) {
    if (!o || !((XmOptional *)o)->has) return def;
    return *(int64_t *)xm_opt_data(o);
}

/* closure accessors */
void *xm_closure_fn(XmClosure *c) { return c ? c->fn : NULL; }
void *xm_closure_env(XmClosure *c) { return c ? c->env : NULL; }

/* unknown boxing helpers */
void *xm_box_bool_i64(int64_t v) { return xm_box_i64(XM_TYPE_BOOL, v ? 1 : 0); }
void *xm_box_char_i64(int64_t v) { return xm_box_i64(XM_TYPE_CHAR, v); }
void *xm_box_unknown(void *v) { return v; }

/* string indexing for codegen */
int64_t xm_str_char_at_i64(XmString *s, int64_t i) { return xm_str_char_at(s, i); }
int64_t xm_str_len_i64(XmString *s) { return xm_str_len(s); }
int64_t xm_str_byte_len_i64(XmString *s) { return xm_str_byte_len(s); }

/* enum registry for .name() and unknown formatting */
typedef struct XmEnumInfo {
    int64_t type_id;
    const char **names;
    const int64_t *values;
    int64_t count;
} XmEnumInfo;

static XmEnumInfo *xm_enums = NULL;
static int64_t xm_enums_len = 0;

void xm_register_enum_info(int64_t type_id, const char **names, const int64_t *values, int64_t count) {
    xm_enums = (XmEnumInfo *)realloc(xm_enums, (size_t)(xm_enums_len + 1) * sizeof(XmEnumInfo));
    if (!xm_enums) xm_fatal("out of memory");
    xm_enums[xm_enums_len].type_id = type_id;
    xm_enums[xm_enums_len].names = names;
    xm_enums[xm_enums_len].values = values;
    xm_enums[xm_enums_len].count = count;
    xm_enums_len++;
}

XmString *xm_enum_name(int64_t type_id, int64_t value) {
    for (int64_t i = 0; i < xm_enums_len; i++) {
        if (xm_enums[i].type_id == type_id) {
            for (int64_t j = 0; j < xm_enums[i].count; j++) {
                if (xm_enums[i].values[j] == value) return xm_str_cstr(xm_enums[i].names[j]);
            }
            return xm_str_cstr("");
        }
    }
    return xm_str_cstr("");
}

XmString *xm_enum_to_string(int64_t type_id, int64_t value) {
    XmString *s = xm_enum_name(type_id, value);
    if (s && s->byte_len > 0) return s;
    if (s) xm_release(s);
    return xm_str_from_i64(value);
}

int64_t xm_enum_value_by_index(int64_t type_id, int64_t idx, int64_t *out) {
    for (int64_t i = 0; i < xm_enums_len; i++) {
        if (xm_enums[i].type_id == type_id) {
            if (idx < 0 || idx >= xm_enums[i].count) return 0;
            *out = xm_enums[i].values[idx];
            return 1;
        }
    }
    return 0;
}

int64_t xm_enum_count(int64_t type_id) {
    for (int64_t i = 0; i < xm_enums_len; i++) {
        if (xm_enums[i].type_id == type_id) return xm_enums[i].count;
    }
    return 0;
}

/* string helpers for unknown conversions */
XmString *xm_box_to_string_public(void *b) { return xm_box_to_string((XmBox *)b); }


/* generic 8-byte pushers / setters that take raw bytes via a pointer arg */
void xm_vec_set_i64_ptr(XmVector *v, int64_t idx, int64_t *val) { xm_vec_set(v, idx, val); }
void xm_vec_set_f64_ptr(XmVector *v, int64_t idx, double *val) { xm_vec_set(v, idx, val); }
void xm_vec_set_ref_ptr(XmVector *v, int64_t idx, void **val) { xm_vec_set(v, idx, val); }
void xm_vec_push_raw(XmVector *v, const void *val) { xm_vec_push(v, val); }
void xm_vec_push_bool(XmVector *v, int64_t val) { int8_t b = val ? 1 : 0; xm_vec_push(v, &b); }

int64_t xm_vec_get_bool(XmVector *v, int64_t idx) { void *slot = xm_vec_get(v, idx); return *(int8_t *)slot ? 1 : 0; }
void xm_vec_set_bool(XmVector *v, int64_t idx, int64_t val) { int8_t b = val ? 1 : 0; xm_vec_set(v, idx, &b); }
int64_t xm_vec_pop_bool(XmVector *v) { int8_t out = 0; xm_vec_pop(v, &out); return out ? 1 : 0; }

int64_t xm_array_get_bool(XmArray *a, int64_t idx) { void *slot = xm_array_get(a, idx); return *(int8_t *)slot ? 1 : 0; }
void xm_array_set_bool(XmArray *a, int64_t idx, int64_t val) { int8_t b = val ? 1 : 0; xm_array_set(a, idx, &b); }

/* map: byte-size based getters/setters using pointer arguments */
void *xm_map_get_i64_ptr(XmMap *m, const void *key) { return xm_map_get(m, key); }
void *xm_map_get_f64_ptr(XmMap *m, const void *key) { return xm_map_get(m, key); }
void *xm_map_get_ref_ptr(XmMap *m, const void *key) { return xm_map_get(m, key); }
void *xm_map_get_opt_i64_ptr(XmMap *m, const void *key) {
    void *v = xm_map_get_ptr(m, key);
    if (!v) return NULL;
    int64_t val = *(int64_t *)v;
    return xm_opt_new((int64_t)sizeof(int64_t), 0, &val);
}
void *xm_map_get_opt_f64_ptr(XmMap *m, const void *key) {
    void *v = xm_map_get_ptr(m, key);
    if (!v) return NULL;
    double val = *(double *)v;
    return xm_opt_new((int64_t)sizeof(double), 0, &val);
}
void *xm_map_get_opt_ref_ptr(XmMap *m, const void *key) {
    void *v = xm_map_get_ptr(m, key);
    if (!v) return NULL;
    void *val = *(void **)v;
    return xm_opt_new((int64_t)sizeof(void *), 1, &val);
}

/* bytes-based container constructors (elem size in bytes, ref flag 0/1) */
XmVector *xm_vec_new_sz(int64_t elem_size, int64_t elem_ref) { return xm_vec_new(elem_size, elem_ref); }
XmArray *xm_array_new_sz(int64_t len, int64_t elem_size, int64_t elem_ref) { return xm_array_new(len, elem_size, elem_ref); }
XmMap *xm_map_new_sz(int64_t key_size, int64_t val_size, int64_t key_kind, int64_t key_ref, int64_t val_ref) { return xm_map_new(key_size, val_size, key_kind, key_ref, val_ref); }
XmSet *xm_set_new_sz(int64_t elem_size, int64_t elem_ref, int64_t kind) { return xm_set_new(elem_size, elem_ref, kind); }

/* pop with element size: returns pointer to a stack slot filled by caller */
void xm_vec_pop_to(XmVector *v, void *out) { xm_vec_pop(v, out); }

/* boxing helpers for unknown */
void *xm_box_i8(int64_t v) { return xm_box_i64(XM_TYPE_I8, v); }
void *xm_box_i16(int64_t v) { return xm_box_i64(XM_TYPE_I16, v); }
void *xm_box_i32(int64_t v) { return xm_box_i64(XM_TYPE_I32, v); }
void *xm_box_i64_v(int64_t v) { return xm_box_i64(XM_TYPE_I64, v); }
void *xm_box_u8(int64_t v) { return xm_box_i64(XM_TYPE_U8, v); }
void *xm_box_u16(int64_t v) { return xm_box_i64(XM_TYPE_U16, v); }
void *xm_box_u32(int64_t v) { return xm_box_i64(XM_TYPE_U32, v); }
void *xm_box_u64(uint64_t v) { return xm_box_i64(XM_TYPE_U64, (int64_t)v); }
void *xm_box_byte(int64_t v) { return xm_box_i64(XM_TYPE_BYTE, v); }
void *xm_box_f64_v(double v) { return xm_box_f64(XM_TYPE_F64, v); }
void *xm_box_string(void *s) { return xm_box_ref(XM_TYPE_STRING, s); }
void *xm_box_decimal(void *d) { return xm_box_ref(XM_TYPE_DECIMAL, d); }
void *xm_box_obj(void *o) { return xm_box_ref(XM_TYPE_UNKNOWN, o); }
void *xm_box_ptr(void *p) {
    box_init();
    XmBox *b = (XmBox *)xm_alloc((int64_t)sizeof(XmBox), &xm_ti_box);
    b->type_id = XM_TYPE_POINTER;
    b->obj = p;
    b->is_ref = 0;
    return b;
}

int64_t xm_box_is_type(void *b, int64_t tid) { return xm_box_is(b, tid); }
int64_t xm_box_get_int(void *b, int64_t tid) { return xm_box_get_i64(b, tid); }
double xm_box_get_flt(void *b, int64_t tid) { return xm_box_get_f64(b, tid); }
void *xm_box_get_obj(void *b, int64_t tid) { return xm_box_get_ref(b, tid); }

int64_t xm_box_to_bool(void *b) {
    if (!b) return 0;
    XmBox *x = (XmBox *)b;
    if (x->type_id == XM_TYPE_BOOL) return x->i != 0;
    if (x->type_id == XM_TYPE_I32 || x->type_id == XM_TYPE_I64) return x->i != 0;
    if (x->type_id == XM_TYPE_F64) return x->f != 0;
    return x->obj != NULL;
}

XmString *xm_str_concat_new(XmString *a, XmString *b) { return xm_str_concat(a, b); }

/* common conversions */
XmString *xm_i64_to_str(int64_t v) { return xm_str_from_i64(v); }
XmString *xm_u64_to_str(uint64_t v) { return xm_str_from_u64(v); }
XmString *xm_f64_to_str(double v) { return xm_str_from_f64(v); }
XmString *xm_bool_to_str(int64_t v) { return xm_str_from_bool(v); }

/* float mod and math */
double xm_fmod(double a, double b) { return fmod(a, b); }

/* misc: discard helper for string (returns nothing) */
void xm_nop(void) {}

/* ensure printf-like debug for type ids */
void xm_debug_print_i64(int64_t v) { if (!xm_repl_muted) printf("%lld\n", (long long)v); }


/* Register a delegate interface: an interface type_id whose method table
   entries contain a dispatcher symbol (fn = interface method thunk). */
void xm_register_interface_delegate(int64_t iface_id, const int64_t *method_ids, void **fns, int64_t count) {
    static XmTypeInfo *delegs = NULL;
    static int64_t delegs_n = 0;
    /* We keep the interface type info as a standard XmTypeInfo with methods. */
    (void)iface_id; (void)method_ids; (void)fns; (void)count; (void)delegs; (void)delegs_n;
}

/* safe numeric conversion helpers */
double xm_i64_to_f64(int64_t v) { return (double)v; }
int64_t xm_f64_to_i64(double v) { return (int64_t)v; }

/* ------------------------------------------------------------------ */
/* Additional helpers used by the first Go code generator              */
/* ------------------------------------------------------------------ */

void *xm_env_alloc(int64_t size) {
    if (size <= 0) size = 8;
    void *p = calloc(1, (size_t)size);
    if (!p) xm_fatal("out of memory");
    return p;
}

void *xm_box_as_i64(void *b, int64_t tid) {
    if (!b) return NULL;
    if (!xm_box_is(b, tid)) return NULL;
    int64_t v = xm_box_get_i64(b, tid);
    return xm_opt_new((int64_t)sizeof(int64_t), 0, &v);
}
void *xm_box_as_f64(void *b, int64_t tid) {
    if (!b) return NULL;
    if (!xm_box_is(b, tid)) return NULL;
    double v = xm_box_get_f64(b, tid);
    return xm_opt_new((int64_t)sizeof(double), 0, &v);
}
void *xm_box_as_ref(void *b, int64_t tid) {
    if (!b) return NULL;
    if (!xm_box_is(b, tid)) return NULL;
    void *v = xm_box_get_ref(b, tid);
    return xm_opt_new((int64_t)sizeof(void *), 1, &v);
}
int64_t xm_box_is_tid(void *b, int64_t tid) {
    return xm_box_is(b, tid);
}
double xm_opt_get_or_f64(void *o, double def) {
    if (!o || !((XmOptional *)o)->has) return def;
    return *(double *)xm_opt_data(o);
}
void *xm_box_obj_tid(void *o, int64_t tid) {
    return xm_box_ref(tid, o);
}

static void *xm_json_unbox_obj(void *box) {
    if (!box) return NULL;
    XmBox *b = (XmBox *)box;
    if (b->is_ref) return b->obj;
    return NULL;
}

static void *xm_json_box_slot(int64_t tid, int64_t elem_size, int64_t elem_ref, void *slot) {
    if (elem_ref) {
        void *obj = slot ? *(void **)slot : NULL;
        if (!obj) return xm_box_ref(tid ? tid : 18, NULL);
        XmTypeInfo *ti = xm_ti_of(obj);
        int64_t use = tid;
        if (ti && ti->type_id) use = ti->type_id;
        if (use == 0) use = 18;
        return xm_box_ref(use, obj);
    }
    if (!slot) return xm_box_i64(tid ? tid : 5, 0);
    if (tid == 15 || (tid == 0 && elem_size == 8 && 0)) {
        return xm_box_f64(15, *(double *)slot);
    }
    if (tid == 2 || tid == 13 || tid == 14 || (tid >= 3 && tid <= 12)) {
        int64_t v = 0;
        if (elem_size == 1) v = *(int8_t *)slot;
        else if (elem_size == 2) v = *(int16_t *)slot;
        else if (elem_size == 4) v = *(int32_t *)slot;
        else v = *(int64_t *)slot;
        if (tid == 0) tid = elem_size == 4 ? 5 : 6;
        return xm_box_i64(tid, v);
    }
    if (tid == 15) return xm_box_f64(15, *(double *)slot);
    if (elem_size == 1) return xm_box_i64(tid ? tid : 2, *(int8_t *)slot);
    if (elem_size == 4) return xm_box_i64(tid ? tid : 5, *(int32_t *)slot);
    if (elem_size == 8) {
        if (tid == 15) return xm_box_f64(15, *(double *)slot);
        return xm_box_i64(tid ? tid : 6, *(int64_t *)slot);
    }
    return xm_box_i64(5, 0);
}

static int64_t xm_json_seq_kind(void *obj, int64_t *len, int64_t *elem_size, int64_t *elem_ref, int64_t *elem_tid, char **data) {
    XmTypeInfo *ti = xm_ti_of(obj);
    if (!ti) return 0;
    if (ti->type_id == 19) {
        XmVector *v = (XmVector *)obj;
        *len = v->len;
        *elem_size = v->elem_size;
        *elem_ref = v->elem_ref;
        *elem_tid = v->elem_tid;
        *data = v->data;
        return 19;
    }
    if (ti->type_id == 27) {
        XmArray *a = (XmArray *)obj;
        *len = a->len;
        *elem_size = a->elem_size;
        *elem_ref = a->elem_ref;
        *elem_tid = a->elem_tid;
        *data = a->data;
        return 27;
    }
    return 0;
}

int64_t runtime_json_is_seq(void *box) {
    void *obj = xm_json_unbox_obj(box);
    int64_t len = 0, es = 0, er = 0, et = 0;
    char *data = NULL;
    return xm_json_seq_kind(obj, &len, &es, &er, &et, &data) ? 1 : 0;
}

int64_t runtime_json_seq_len(void *box) {
    void *obj = xm_json_unbox_obj(box);
    int64_t len = 0, es = 0, er = 0, et = 0;
    char *data = NULL;
    if (!xm_json_seq_kind(obj, &len, &es, &er, &et, &data)) return 0;
    return len;
}

void *runtime_json_seq_get(void *box, int64_t idx) {
    void *obj = xm_json_unbox_obj(box);
    int64_t len = 0, es = 0, er = 0, et = 0;
    char *data = NULL;
    if (!xm_json_seq_kind(obj, &len, &es, &er, &et, &data)) return xm_box_ref(18, NULL);
    if (idx < 0 || idx >= len || !data) return xm_box_ref(18, NULL);
    return xm_json_box_slot(et, es, er, data + idx * es);
}

static const char *xm_json_skip_ws(const char *s) {
    while (s && (*s == ' ' || *s == '\n' || *s == '\t' || *s == '\r')) s++;
    return s;
}

static const char *xm_json_parse_value_end(const char *s) {
    s = xm_json_skip_ws(s);
    if (!s || !*s) return s;
    if (*s == '"') {
        s++;
        while (*s) {
            if (*s == '"' && *(s - 1) != '\\') return s + 1;
            s++;
        }
        return s;
    }
    if (*s == '{' || *s == '[') {
        char open = *s, close = *s == '{' ? '}' : ']';
        int depth = 0;
        int in_str = 0;
        while (*s) {
            if (*s == '"' && (s == NULL || *(s - 1) != '\\')) in_str = !in_str;
            if (!in_str) {
                if (*s == open) depth++;
                else if (*s == close) {
                    depth--;
                    if (depth == 0) return s + 1;
                }
            }
            s++;
        }
        return s;
    }
    while (*s && *s != ',' && *s != ']' && *s != '}' && *s != ' ') s++;
    return s;
}

static void xm_json_store_parsed(int64_t tid, int64_t elem_size, int64_t elem_ref, void *slot, const char *raw, int64_t n) {
    char buf[256];
    if (n < 0) n = 0;
    if (n > 255) n = 255;
    memcpy(buf, raw, (size_t)n);
    buf[n] = 0;
    const char *s = xm_json_skip_ws(buf);
    if (elem_ref) {
        void *obj = NULL;
        if (tid == 16 || (s[0] == '"')) {
            const char *a = s;
            if (*a == '"') a++;
            int64_t L = (int64_t)strlen(a);
            if (L > 0 && a[L - 1] == '"') L--;
            obj = xm_str_new(a, L);
        }
        *(void **)slot = obj;
        return;
    }
    if (tid == 15) {
        *(double *)slot = strtod(s, NULL);
        return;
    }
    if (tid == 2) {
        *(int8_t *)slot = (strncmp(s, "true", 4) == 0) ? 1 : 0;
        return;
    }
    int64_t v = strtoll(s, NULL, 10);
    if (elem_size == 1) *(int8_t *)slot = (int8_t)v;
    else if (elem_size == 2) *(int16_t *)slot = (int16_t)v;
    else if (elem_size == 4) *(int32_t *)slot = (int32_t)v;
    else *(int64_t *)slot = v;
}

void runtime_json_fill_seq(XmString *text, void *box) {
    void *obj = xm_json_unbox_obj(box);
    if (!obj || !text || !text->data) return;
    XmTypeInfo *ti = xm_ti_of(obj);
    if (!ti || ti->type_id != 19) return;
    XmVector *v = (XmVector *)obj;
    const char *s = xm_json_skip_ws(text->data);
    if (*s != '[') return;
    s++;
    while (1) {
        s = xm_json_skip_ws(s);
        if (*s == ']' || *s == 0) break;
        const char *start = s;
        const char *end = xm_json_parse_value_end(s);
        char tmp[8];
        memset(tmp, 0, sizeof(tmp));
        void *slot = v->elem_size <= 8 ? (void *)tmp : malloc((size_t)v->elem_size);
        if (!slot) xm_fatal("out of memory");
        memset(slot, 0, (size_t)v->elem_size);
        xm_json_store_parsed(v->elem_tid, v->elem_size, v->elem_ref, slot, start, (int64_t)(end - start));
        xm_vec_push(v, slot);
        if (v->elem_ref) {
            void *p = *(void **)slot;
            if (p) xm_release(p);
        }
        if (slot != tmp) free(slot);
        s = xm_json_skip_ws(end);
        if (*s == ',') s++;
    }
}

#include "fiber.c"
#include "reflect.c"
