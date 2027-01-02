/* Node.js Buffer runtime. Included from runtime.c after string helpers. */

typedef struct XmBufStore {
    XmHeader h;
    int64_t byte_len;
    uint8_t *bytes;
} XmBufStore;

typedef struct XmBuffer {
    XmHeader h;
    XmBufStore *store;
    int64_t offset;
    int64_t len;
} XmBuffer;

int64_t xm_buf_pool_size = 65536;
int64_t xm_buf_inspect_max = 50;
static XmBufStore *xm_buf_pool = NULL;
static int64_t xm_buf_pool_off = 0;
static pthread_mutex_t xm_buf_pool_mu = PTHREAD_MUTEX_INITIALIZER;

static void xm_buf_store_dtor(void *p) {
    XmBufStore *s = (XmBufStore *)p;
    free(s->bytes);
    s->bytes = NULL;
}

static void xm_buffer_dtor(void *p) {
    XmBuffer *b = (XmBuffer *)p;
    xm_release(b->store);
    b->store = NULL;
}

XmTypeInfo xm_ti_bufstore = {
    "buffer_store", 30, XM_KIND_RUNTIME, -1, NULL, 0, xm_buf_store_dtor, NULL, 0
};
XmTypeInfo xm_ti_buffer = {
    "buffer", XM_TYPE_BUFFER, XM_KIND_BUILTIN, -1, NULL, 0, xm_buffer_dtor, NULL, 0
};

static XmBufStore *xm_buf_store_new(int64_t n, int zero) {
    XmBufStore *s = (XmBufStore *)xm_alloc((int64_t)sizeof(XmBufStore), &xm_ti_bufstore);
    s->byte_len = n;
    s->bytes = (uint8_t *)(zero ? calloc((size_t)(n > 0 ? n : 1), 1) : malloc((size_t)(n > 0 ? n : 1)));
    if (!s->bytes) xm_fatal("out of memory");
    return s;
}

static XmBuffer *xm_buf_wrap(XmBufStore *store, int64_t off, int64_t len) {
    XmBuffer *b = (XmBuffer *)xm_alloc((int64_t)sizeof(XmBuffer), &xm_ti_buffer);
    b->store = store;
    xm_retain(store);
    b->offset = off;
    b->len = len;
    return b;
}

static void xm_buf_check(XmBuffer *b) {
    if (!b) xm_fatal("nil buffer");
}

static uint8_t *xm_buf_ptr(XmBuffer *b) {
    xm_buf_check(b);
    return b->store->bytes + b->offset;
}

static int64_t xm_buf_max_length(void) { return 2147483647LL; }

static void xm_buf_check_size(int64_t size) {
    if (size < 0 || size > xm_buf_max_length()) xm_fatal("invalid buffer size");
}

static int xm_is_power_of_two(int64_t n) {
    return n > 0 && (n & (n - 1)) == 0;
}

XmBuffer *xm_buf_alloc_unsafe_slow(int64_t size, int64_t alignment) {
    xm_buf_check_size(size);
    if (alignment > 0) {
        if (!xm_is_power_of_two(alignment) || alignment > (1 << 30)) xm_fatal("invalid buffer alignment");
        int64_t extra = alignment - 1;
        XmBufStore *st = xm_buf_store_new(size + extra, 0);
        uintptr_t addr = (uintptr_t)st->bytes;
        int64_t off = (int64_t)((alignment - (addr % (uintptr_t)alignment)) % (uintptr_t)alignment);
        return xm_buf_wrap(st, off, size);
    }
    XmBufStore *st = xm_buf_store_new(size, 0);
    return xm_buf_wrap(st, 0, size);
}

XmBuffer *xm_buf_alloc(int64_t size) {
    xm_buf_check_size(size);
    XmBufStore *st = xm_buf_store_new(size, 1);
    return xm_buf_wrap(st, 0, size);
}

XmBuffer *xm_buf_alloc_unsafe(int64_t size, int64_t alignment) {
    xm_buf_check_size(size);
    if (alignment > 0) return xm_buf_alloc_unsafe_slow(size, alignment);
    pthread_mutex_lock(&xm_buf_pool_mu);
    int64_t half = xm_buf_pool_size >> 1;
    if (size > 0 && size < half) {
        if (!xm_buf_pool || xm_buf_pool_off + size > xm_buf_pool_size) {
            if (xm_buf_pool) xm_release(xm_buf_pool);
            xm_buf_pool = xm_buf_store_new(xm_buf_pool_size, 0);
            xm_buf_pool_off = 0;
        }
        int64_t off = xm_buf_pool_off;
        xm_buf_pool_off += size;
        XmBufStore *st = xm_buf_pool;
        xm_retain(st);
        pthread_mutex_unlock(&xm_buf_pool_mu);
        XmBuffer *b = xm_buf_wrap(st, off, size);
        xm_release(st);
        return b;
    }
    pthread_mutex_unlock(&xm_buf_pool_mu);
    return xm_buf_alloc_unsafe_slow(size, 0);
}

int64_t xm_buf_len(XmBuffer *b) { xm_buf_check(b); return b->len; }
int64_t xm_buf_byte_offset(XmBuffer *b) { xm_buf_check(b); return b->offset; }

int64_t xm_buf_get(XmBuffer *b, int64_t i) {
    xm_buf_check(b);
    if (i < 0 || i >= b->len) xm_fatal("buffer index out of range");
    return xm_buf_ptr(b)[i];
}

void xm_buf_set_byte(XmBuffer *b, int64_t i, int64_t v) {
    xm_buf_check(b);
    if (i < 0 || i >= b->len) xm_fatal("buffer index out of range");
    xm_buf_ptr(b)[i] = (uint8_t)(v & 255);
}

int64_t xm_buf_at(XmBuffer *b, int64_t i) {
    xm_buf_check(b);
    if (i < 0) i += b->len;
    return xm_buf_get(b, i);
}

static int xm_enc_is(XmString *enc, const char *a, const char *b, const char *c, const char *d) {
    if (!enc) return 0;
    const char *s = xm_str_utf8(enc);
    char tmp[32];
    size_t n = strlen(s);
    if (n >= sizeof(tmp)) return 0;
    for (size_t i = 0; i < n; i++) {
        char ch = s[i];
        if (ch >= 'A' && ch <= 'Z') ch = (char)(ch + 32);
        tmp[i] = ch;
    }
    tmp[n] = 0;
    return (a && !strcmp(tmp, a)) || (b && !strcmp(tmp, b)) || (c && !strcmp(tmp, c)) || (d && !strcmp(tmp, d));
}

int64_t xm_buf_is_encoding(XmString *enc) {
    return xm_enc_is(enc, "utf8", "utf-8", NULL, NULL) ||
           xm_enc_is(enc, "utf16le", "utf-16le", "ucs2", "ucs-2") ||
           xm_enc_is(enc, "latin1", "binary", NULL, NULL) ||
           xm_enc_is(enc, "ascii", NULL, NULL, NULL) ||
           xm_enc_is(enc, "base64", NULL, NULL, NULL) ||
           xm_enc_is(enc, "base64url", NULL, NULL, NULL) ||
           xm_enc_is(enc, "hex", NULL, NULL, NULL);
}

static int xm_hex_val(char c) {
    if (c >= '0' && c <= '9') return c - '0';
    if (c >= 'a' && c <= 'f') return c - 'a' + 10;
    if (c >= 'A' && c <= 'F') return c - 'A' + 10;
    return -1;
}

static int xm_b64_val(char c, int url) {
    if (c >= 'A' && c <= 'Z') return c - 'A';
    if (c >= 'a' && c <= 'z') return c - 'a' + 26;
    if (c >= '0' && c <= '9') return c - '0' + 52;
    if (c == '+' || (url && c == '-')) return 62;
    if (c == '/' || (url && c == '_')) return 63;
    return -1;
}

static XmBuffer *xm_buf_from_bytes(const uint8_t *p, int64_t n) {
    XmBuffer *b = xm_buf_alloc_unsafe(n, 0);
    if (n > 0) memcpy(xm_buf_ptr(b), p, (size_t)n);
    return b;
}

XmBuffer *xm_buf_from_string(XmString *text, XmString *encoding) {
    if (!text) xm_fatal("nil string");
    if (!encoding) encoding = xm_str_new("utf8", 4);
    if (xm_enc_is(encoding, "utf8", "utf-8", NULL, NULL)) {
        const char *s = xm_str_utf8(text);
        return xm_buf_from_bytes((const uint8_t *)s, xm_str_utf8_len(text));
    }
    if (xm_enc_is(encoding, "hex", NULL, NULL, NULL)) {
        const char *s = xm_str_utf8(text);
        int64_t n = xm_str_utf8_len(text);
        int64_t outn = 0;
        uint8_t *tmp = (uint8_t *)malloc((size_t)n / 2 + 1);
        if (!tmp) xm_fatal("out of memory");
        for (int64_t i = 0; i + 1 < n; ) {
            int hi = xm_hex_val(s[i]);
            if (hi < 0) break;
            int lo = xm_hex_val(s[i + 1]);
            if (lo < 0) break;
            tmp[outn++] = (uint8_t)((hi << 4) | lo);
            i += 2;
        }
        XmBuffer *b = xm_buf_from_bytes(tmp, outn);
        free(tmp);
        return b;
    }
    if (xm_enc_is(encoding, "latin1", "binary", "ascii", NULL)) {
        uint8_t *tmp = (uint8_t *)malloc((size_t)text->len + 1);
        if (!tmp) xm_fatal("out of memory");
        for (int64_t i = 0; i < text->len; i++) tmp[i] = (uint8_t)(xm_str_unit_at(text, i) & 0xFF);
        XmBuffer *b = xm_buf_from_bytes(tmp, text->len);
        free(tmp);
        return b;
    }
    if (xm_enc_is(encoding, "utf16le", "utf-16le", "ucs2", "ucs-2")) {
        uint8_t *tmp = (uint8_t *)malloc((size_t)text->len * 2 + 1);
        if (!tmp) xm_fatal("out of memory");
        for (int64_t i = 0; i < text->len; i++) {
            uint16_t u = (uint16_t)xm_str_unit_at(text, i);
            tmp[i * 2] = (uint8_t)(u & 0xFF);
            tmp[i * 2 + 1] = (uint8_t)(u >> 8);
        }
        XmBuffer *b = xm_buf_from_bytes(tmp, text->len * 2);
        free(tmp);
        return b;
    }
    if (xm_enc_is(encoding, "base64", "base64url", NULL, NULL)) {
        int url = xm_enc_is(encoding, "base64url", NULL, NULL, NULL);
        const char *s = xm_str_utf8(text);
        int64_t n = xm_str_utf8_len(text);
        uint8_t *tmp = (uint8_t *)malloc((size_t)n + 1);
        if (!tmp) xm_fatal("out of memory");
        int64_t outn = 0;
        int val = 0, valb = -8;
        for (int64_t i = 0; i < n; i++) {
            unsigned char c = (unsigned char)s[i];
            if (c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '=') continue;
            int d = xm_b64_val((char)c, url || 1);
            if (d < 0) continue;
            val = (val << 6) | d;
            valb += 6;
            if (valb >= 0) {
                tmp[outn++] = (uint8_t)((val >> valb) & 0xFF);
                valb -= 8;
            }
        }
        XmBuffer *b = xm_buf_from_bytes(tmp, outn);
        free(tmp);
        return b;
    }
    xm_fatal("unknown encoding");
    return NULL;
}

XmBuffer *xm_buf_from_vec_i32(XmVector *v) {
    int64_t n = v ? v->len : 0;
    XmBuffer *b = xm_buf_alloc_unsafe(n, 0);
    for (int64_t i = 0; i < n; i++) {
        int64_t x;
        if (v->elem_size == 1) x = *(uint8_t *)xm_vec_get(v, i);
        else if (v->elem_size == 4) x = *(int32_t *)xm_vec_get(v, i);
        else x = *(int64_t *)xm_vec_get(v, i);
        xm_buf_ptr(b)[i] = (uint8_t)(x & 255);
    }
    return b;
}

XmBuffer *xm_buf_from_buf(XmBuffer *src) {
    xm_buf_check(src);
    XmBuffer *b = xm_buf_alloc_unsafe(src->len, 0);
    if (src->len > 0) memcpy(xm_buf_ptr(b), xm_buf_ptr(src), (size_t)src->len);
    return b;
}

XmBuffer *xm_buf_concat(XmVector *list, int64_t total) {
    int64_t n = list ? list->len : 0;
    int64_t sum = 0;
    for (int64_t i = 0; i < n; i++) {
        XmBuffer *b = *(XmBuffer **)xm_vec_get(list, i);
        if (b) sum += b->len;
    }
    if (total < 0) total = sum;
    xm_buf_check_size(total);
    XmBuffer *out = xm_buf_alloc_unsafe(total, 0);
    memset(xm_buf_ptr(out), 0, (size_t)total);
    int64_t off = 0;
    for (int64_t i = 0; i < n && off < total; i++) {
        XmBuffer *b = *(XmBuffer **)xm_vec_get(list, i);
        if (!b) continue;
        int64_t take = b->len;
        if (off + take > total) take = total - off;
        memcpy(xm_buf_ptr(out) + off, xm_buf_ptr(b), (size_t)take);
        off += take;
    }
    return out;
}

static const char xm_b64_alpha[] = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
static const char xm_b64url_alpha[] = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";

static XmString *xm_buf_encode_b64(const uint8_t *p, int64_t n, int url) {
    const char *alpha = url ? xm_b64url_alpha : xm_b64_alpha;
    int64_t outn = ((n + 2) / 3) * 4;
    char *out = (char *)malloc((size_t)outn + 1);
    if (!out) xm_fatal("out of memory");
    int64_t o = 0;
    for (int64_t i = 0; i < n; i += 3) {
        int v = p[i] << 16;
        if (i + 1 < n) v |= p[i + 1] << 8;
        if (i + 2 < n) v |= p[i + 2];
        out[o++] = alpha[(v >> 18) & 63];
        out[o++] = alpha[(v >> 12) & 63];
        if (i + 1 < n) out[o++] = alpha[(v >> 6) & 63];
        else if (!url) out[o++] = '=';
        if (i + 2 < n) out[o++] = alpha[v & 63];
        else if (!url) out[o++] = '=';
    }
    out[o] = 0;
    XmString *s = xm_str_new(out, o);
    free(out);
    return s;
}

XmString *xm_buf_to_string(XmBuffer *b, XmString *encoding, int64_t start, int64_t end) {
    xm_buf_check(b);
    if (start < 0) start = 0;
    if (end < 0 || end > b->len) end = b->len;
    if (end < start) end = start;
    const uint8_t *p = xm_buf_ptr(b) + start;
    int64_t n = end - start;
    if (!encoding) encoding = xm_str_new("utf8", 4);
    if (xm_enc_is(encoding, "utf8", "utf-8", NULL, NULL)) {
        return xm_str_new((const char *)p, n);
    }
    if (xm_enc_is(encoding, "hex", NULL, NULL, NULL)) {
        char *out = (char *)malloc((size_t)n * 2 + 1);
        if (!out) xm_fatal("out of memory");
        static const char *hexd = "0123456789abcdef";
        for (int64_t i = 0; i < n; i++) {
            out[i * 2] = hexd[p[i] >> 4];
            out[i * 2 + 1] = hexd[p[i] & 15];
        }
        XmString *s = xm_str_new(out, n * 2);
        free(out);
        return s;
    }
    if (xm_enc_is(encoding, "latin1", "binary", NULL, NULL)) {
        uint16_t *u = (uint16_t *)malloc((size_t)n * sizeof(uint16_t) + 2);
        if (!u) xm_fatal("out of memory");
        for (int64_t i = 0; i < n; i++) u[i] = p[i];
        return xm_str_from_u16_owned(u, n);
    }
    if (xm_enc_is(encoding, "ascii", NULL, NULL, NULL)) {
        uint16_t *u = (uint16_t *)malloc((size_t)n * sizeof(uint16_t) + 2);
        if (!u) xm_fatal("out of memory");
        for (int64_t i = 0; i < n; i++) u[i] = p[i] & 0x7F;
        return xm_str_from_u16_owned(u, n);
    }
    if (xm_enc_is(encoding, "utf16le", "utf-16le", "ucs2", "ucs-2")) {
        int64_t units = n / 2;
        uint16_t *u = (uint16_t *)malloc((size_t)units * sizeof(uint16_t) + 2);
        if (!u) xm_fatal("out of memory");
        for (int64_t i = 0; i < units; i++) u[i] = (uint16_t)(p[i * 2] | (p[i * 2 + 1] << 8));
        return xm_str_from_u16_owned(u, units);
    }
    if (xm_enc_is(encoding, "base64", NULL, NULL, NULL)) return xm_buf_encode_b64(p, n, 0);
    if (xm_enc_is(encoding, "base64url", NULL, NULL, NULL)) return xm_buf_encode_b64(p, n, 1);
    xm_fatal("unknown encoding");
    return NULL;
}

XmString *xm_buf_slice_enc(XmBuffer *b, XmString *encoding, int64_t start, int64_t end) {
    xm_buf_check(b);
    if (end > b->len) xm_fatal("buffer slice end out of range");
    return xm_buf_to_string(b, encoding, start, end);
}

int64_t xm_buf_write(XmBuffer *b, XmString *text, int64_t offset, int64_t length, XmString *encoding) {
    xm_buf_check(b);
    if (offset < 0 || offset > b->len) xm_fatal("buffer write offset out of range");
    if (length < 0) length = b->len - offset;
    if (offset + length > b->len) length = b->len - offset;
    XmBuffer *tmp = xm_buf_from_string(text, encoding);
    int64_t n = tmp->len < length ? tmp->len : length;
    memcpy(xm_buf_ptr(b) + offset, xm_buf_ptr(tmp), (size_t)n);
    xm_release(tmp);
    return n;
}

int64_t xm_buf_byte_length_str(XmString *text, XmString *encoding) {
    XmBuffer *b = xm_buf_from_string(text, encoding);
    int64_t n = b->len;
    xm_release(b);
    return n;
}

int64_t xm_buf_compare(XmBuffer *a, XmBuffer *b) {
    xm_buf_check(a); xm_buf_check(b);
    int64_t n = a->len < b->len ? a->len : b->len;
    int r = n ? memcmp(xm_buf_ptr(a), xm_buf_ptr(b), (size_t)n) : 0;
    if (r < 0) return -1;
    if (r > 0) return 1;
    if (a->len < b->len) return -1;
    if (a->len > b->len) return 1;
    return 0;
}

int64_t xm_buf_equals(XmBuffer *a, XmBuffer *b) {
    return xm_buf_compare(a, b) == 0;
}

XmBuffer *xm_buf_subarray(XmBuffer *b, int64_t start, int64_t end) {
    xm_buf_check(b);
    if (start < 0) start += b->len;
    if (end < 0) end += b->len;
    if (start < 0) start = 0;
    if (end > b->len) end = b->len;
    if (end < start) end = start;
    return xm_buf_wrap(b->store, b->offset + start, end - start);
}

void xm_buf_fill_byte(XmBuffer *b, int64_t v, int64_t offset, int64_t end) {
    xm_buf_check(b);
    if (offset < 0) offset = 0;
    if (end > b->len) end = b->len;
    if (end < offset) return;
    memset(xm_buf_ptr(b) + offset, (int)(v & 255), (size_t)(end - offset));
}

XmBuffer *xm_buf_fill_str(XmBuffer *b, XmString *s, int64_t offset, int64_t end, XmString *encoding) {
    xm_buf_check(b);
    XmBuffer *tmp = xm_buf_from_string(s, encoding);
    if (tmp->len == 0) xm_fatal("invalid buffer fill");
    if (offset < 0) offset = 0;
    if (end > b->len) end = b->len;
    int64_t i = offset;
    while (i < end) {
        int64_t n = tmp->len;
        if (i + n > end) n = end - i;
        memcpy(xm_buf_ptr(b) + i, xm_buf_ptr(tmp), (size_t)n);
        i += n;
        if (n < tmp->len) break;
    }
    xm_release(tmp);
    return b;
}

int64_t xm_buf_index_of_byte(XmBuffer *b, int64_t v, int64_t start, int64_t end, int last) {
    xm_buf_check(b);
    if (start < 0) start += b->len;
    if (end < 0) {
        if (end == -1) end = b->len;
        else end += b->len;
    }
    if (start < 0) start = 0;
    if (end > b->len) end = b->len;
    uint8_t x = (uint8_t)(v & 255);
    if (!last) {
        for (int64_t i = start; i < end; i++) if (xm_buf_ptr(b)[i] == x) return i;
    } else {
        if (start >= b->len) start = b->len - 1;
        for (int64_t i = start; i >= 0 && i < end; i--) if (xm_buf_ptr(b)[i] == x) return i;
    }
    return -1;
}

static int64_t xm_buf_find_bytes(XmBuffer *b, const uint8_t *pat, int64_t pn, int64_t start, int64_t end, int last) {
    if (pn == 0) return start < b->len ? start : b->len;
    if (!last) {
        for (int64_t i = start; i + pn <= end; i++) {
            if (memcmp(xm_buf_ptr(b) + i, pat, (size_t)pn) == 0) return i;
        }
    } else {
        int64_t i = start;
        if (i > end - pn) i = end - pn;
        for (; i >= 0; i--) {
            if (memcmp(xm_buf_ptr(b) + i, pat, (size_t)pn) == 0) return i;
        }
    }
    return -1;
}

int64_t xm_buf_index_of_str(XmBuffer *b, XmString *s, int64_t start, int64_t end, XmString *enc, int last) {
    XmBuffer *p = xm_buf_from_string(s, enc);
    int64_t e = end;
    if (e < 0) e = (e == -1) ? b->len : e + b->len;
    int64_t r = xm_buf_find_bytes(b, xm_buf_ptr(p), p->len, start < 0 ? start + b->len : start, e, last);
    xm_release(p);
    return r;
}

int64_t xm_buf_index_of_buf(XmBuffer *b, XmBuffer *p, int64_t start, int64_t end, int last) {
    xm_buf_check(p);
    int64_t e = end;
    if (e < 0) e = (e == -1) ? b->len : e + b->len;
    return xm_buf_find_bytes(b, xm_buf_ptr(p), p->len, start < 0 ? start + b->len : start, e, last);
}

int64_t xm_buf_copy(XmBuffer *src, XmBuffer *dst, int64_t target_start, int64_t source_start, int64_t source_end) {
    xm_buf_check(src); xm_buf_check(dst);
    if (target_start < 0) target_start = 0;
    if (source_start < 0) source_start = 0;
    if (source_end > src->len) source_end = src->len;
    int64_t n = source_end - source_start;
    if (n < 0) n = 0;
    if (target_start + n > dst->len) n = dst->len - target_start;
    if (n > 0) memmove(xm_buf_ptr(dst) + target_start, xm_buf_ptr(src) + source_start, (size_t)n);
    return n;
}

XmBuffer *xm_buf_reverse(XmBuffer *b) {
    xm_buf_check(b);
    uint8_t *p = xm_buf_ptr(b);
    for (int64_t i = 0, j = b->len - 1; i < j; i++, j--) {
        uint8_t t = p[i]; p[i] = p[j]; p[j] = t;
    }
    xm_retain(b);
    return b;
}

static XmBuffer *xm_buf_swap(XmBuffer *b, int w) {
    xm_buf_check(b);
    if (b->len % w != 0) xm_fatal("buffer length must be a multiple of swap width");
    uint8_t *p = xm_buf_ptr(b);
    for (int64_t i = 0; i < b->len; i += w) {
        for (int k = 0; k < w / 2; k++) {
            uint8_t t = p[i + k];
            p[i + k] = p[i + w - 1 - k];
            p[i + w - 1 - k] = t;
        }
    }
    xm_retain(b);
    return b;
}

XmBuffer *xm_buf_swap16(XmBuffer *b) { return xm_buf_swap(b, 2); }
XmBuffer *xm_buf_swap32(XmBuffer *b) { return xm_buf_swap(b, 4); }
XmBuffer *xm_buf_swap64(XmBuffer *b) { return xm_buf_swap(b, 8); }

static void xm_buf_need(XmBuffer *b, int64_t off, int64_t n) {
    xm_buf_check(b);
    if (off < 0 || off + n > b->len) xm_fatal("buffer offset out of range");
}

int64_t xm_buf_read_uint(XmBuffer *b, int64_t off, int64_t n, int le) {
    xm_buf_need(b, off, n);
    uint8_t *p = xm_buf_ptr(b) + off;
    uint64_t v = 0;
    if (le) {
        for (int64_t i = n - 1; i >= 0; i--) v = (v << 8) | p[i];
    } else {
        for (int64_t i = 0; i < n; i++) v = (v << 8) | p[i];
    }
    return (int64_t)v;
}

int64_t xm_buf_read_int(XmBuffer *b, int64_t off, int64_t n, int le) {
    uint64_t u = (uint64_t)xm_buf_read_uint(b, off, n, le);
    int bits = (int)(n * 8);
    if (bits < 64 && (u & (1ULL << (bits - 1)))) {
        u |= ~((1ULL << bits) - 1);
    }
    return (int64_t)u;
}

int64_t xm_buf_write_uint(XmBuffer *b, uint64_t v, int64_t off, int64_t n, int le) {
    xm_buf_need(b, off, n);
    uint8_t *p = xm_buf_ptr(b) + off;
    if (le) {
        for (int64_t i = 0; i < n; i++) { p[i] = (uint8_t)(v & 255); v >>= 8; }
    } else {
        for (int64_t i = n - 1; i >= 0; i--) { p[i] = (uint8_t)(v & 255); v >>= 8; }
    }
    return off + n;
}

double xm_buf_read_f32(XmBuffer *b, int64_t off, int le) {
    uint32_t u = (uint32_t)xm_buf_read_uint(b, off, 4, le);
    float f;
    memcpy(&f, &u, 4);
    return (double)f;
}

double xm_buf_read_f64(XmBuffer *b, int64_t off, int le) {
    uint64_t u = (uint64_t)xm_buf_read_uint(b, off, 8, le);
    double f;
    memcpy(&f, &u, 8);
    return f;
}

int64_t xm_buf_write_f32(XmBuffer *b, double v, int64_t off, int le) {
    float f = (float)v;
    uint32_t u;
    memcpy(&u, &f, 4);
    return xm_buf_write_uint(b, u, off, 4, le);
}

int64_t xm_buf_write_f64(XmBuffer *b, double v, int64_t off, int le) {
    uint64_t u;
    memcpy(&u, &v, 8);
    return xm_buf_write_uint(b, u, off, 8, le);
}

int64_t xm_buf_is_ascii(XmBuffer *b) {
    xm_buf_check(b);
    for (int64_t i = 0; i < b->len; i++) if (xm_buf_ptr(b)[i] > 0x7F) return 0;
    return 1;
}

int64_t xm_buf_is_utf8(XmBuffer *b) {
    xm_buf_check(b);
    const uint8_t *p = xm_buf_ptr(b);
    int64_t n = b->len, i = 0;
    while (i < n) {
        uint8_t c = p[i];
        int extra = 0;
        if (c < 0x80) extra = 0;
        else if ((c >> 5) == 0x6) extra = 1;
        else if ((c >> 4) == 0xE) extra = 2;
        else if ((c >> 3) == 0x1E) extra = 3;
        else return 0;
        if (i + extra >= n) return 0;
        for (int k = 1; k <= extra; k++) if ((p[i + k] & 0xC0) != 0x80) return 0;
        i += extra + 1;
    }
    return 1;
}

int64_t xm_buf_is_latin1_str(XmString *s) {
    if (!s) return 0;
    for (int64_t i = 0; i < s->len; i++) if (xm_str_unit_at(s, i) > 0xFF) return 0;
    return 1;
}

XmString *xm_buf_to_json(XmBuffer *b) {
    xm_buf_check(b);
    char *out = (char *)malloc((size_t)b->len * 4 + 32);
    if (!out) xm_fatal("out of memory");
    int n = snprintf(out, 32, "{\"type\":\"Buffer\",\"data\":[");
    for (int64_t i = 0; i < b->len; i++) {
        n += snprintf(out + n, 8, "%s%u", i ? "," : "", xm_buf_ptr(b)[i]);
    }
    n += snprintf(out + n, 4, "]}");
    XmString *s = xm_str_new(out, n);
    free(out);
    return s;
}

void xm_print_buf(void *bp, int64_t to_err) {
    XmBuffer *b = (XmBuffer *)bp;
    FILE *f = to_err ? stderr : stdout;
    if (!b) { fputs("nil", f); return; }
    fputs("<Buffer", f);
    int64_t n = b->len;
    int64_t max = xm_buf_inspect_max;
    int trunc = 0;
    if (n > max) { n = max; trunc = 1; }
    for (int64_t i = 0; i < n; i++) fprintf(f, " %02x", xm_buf_ptr(b)[i]);
    if (trunc) fputs(" ... ", f);
    fputc('>', f);
}

XmString *xm_buf_inspect(void *bp) {
    XmBuffer *b = (XmBuffer *)bp;
    if (!b) return xm_str_new("nil", 3);
    char *out = (char *)malloc((size_t)xm_buf_inspect_max * 3 + 32);
    if (!out) xm_fatal("out of memory");
    int n = snprintf(out, 16, "<Buffer");
    int64_t m = b->len;
    int trunc = 0;
    if (m > xm_buf_inspect_max) { m = xm_buf_inspect_max; trunc = 1; }
    for (int64_t i = 0; i < m; i++) n += snprintf(out + n, 5, " %02x", xm_buf_ptr(b)[i]);
    if (trunc) n += snprintf(out + n, 8, " ... ");
    n += snprintf(out + n, 3, ">");
    XmString *s = xm_str_new(out, n);
    free(out);
    return s;
}

int64_t xm_buf_pool_size_get(void) { return xm_buf_pool_size; }
void xm_buf_pool_size_set(int64_t v) { if (v > 0) xm_buf_pool_size = v; }
int64_t xm_buf_max_length_get(void) { return xm_buf_max_length(); }
int64_t xm_buf_inspect_max_get(void) { return xm_buf_inspect_max; }
void xm_buf_inspect_max_set(int64_t v) { if (v >= 0) xm_buf_inspect_max = v; }

XmString *xm_buf_atob(XmString *data) {
    XmString *enc = xm_str_new("base64", 6);
    XmBuffer *b = xm_buf_from_string(data, enc);
    XmString *latin = xm_str_new("latin1", 6);
    XmString *out = xm_buf_to_string(b, latin, 0, b->len);
    xm_release(enc); xm_release(latin); xm_release(b);
    return out;
}

XmString *xm_buf_btoa(XmString *data) {
    XmString *latin = xm_str_new("latin1", 6);
    XmBuffer *b = xm_buf_from_string(data, latin);
    XmString *enc = xm_str_new("base64", 6);
    XmString *out = xm_buf_to_string(b, enc, 0, b->len);
    xm_release(enc); xm_release(latin); xm_release(b);
    return out;
}

XmBuffer *xm_buf_transcode(XmBuffer *src, XmString *from, XmString *to) {
    XmString *s = xm_buf_to_string(src, from, 0, src->len);
    if (xm_enc_is(to, "ascii", NULL, NULL, NULL)) {
        uint8_t *tmp = (uint8_t *)malloc((size_t)s->len + 1);
        if (!tmp) xm_fatal("out of memory");
        for (int64_t i = 0; i < s->len; i++) {
            int64_t u = xm_str_unit_at(s, i);
            tmp[i] = (u > 0x7F) ? (uint8_t)'?' : (uint8_t)u;
        }
        XmBuffer *b = xm_buf_from_bytes(tmp, s->len);
        free(tmp);
        xm_release(s);
        return b;
    }
    XmBuffer *b = xm_buf_from_string(s, to);
    xm_release(s);
    return b;
}

XmBuffer *xm_buf_copy_bytes_from(XmBuffer *view, int64_t offset, int64_t length) {
    xm_buf_check(view);
    if (offset < 0) offset = 0;
    if (length < 0) length = view->len - offset;
    if (offset + length > view->len) length = view->len - offset;
    return xm_buf_from_bytes(xm_buf_ptr(view) + offset, length);
}

void xm_buf_set_buf(XmBuffer *dst, XmBuffer *src, int64_t offset) {
    xm_buf_copy(src, dst, offset, 0, src->len);
}

void xm_buf_set_vec(XmBuffer *dst, XmVector *v, int64_t offset) {
    XmBuffer *tmp = xm_buf_from_vec_i32(v);
    xm_buf_set_buf(dst, tmp, offset);
    xm_release(tmp);
}

XmBuffer *xm_buf_alloc_fill_byte(int64_t size, int64_t fill) {
    XmBuffer *b = xm_buf_alloc(size);
    xm_buf_fill_byte(b, fill, 0, size);
    return b;
}

int64_t xm_buf_string_length(XmBuffer *b, XmString *encoding) {
    XmString *s = xm_buf_to_string(b, encoding, 0, b->len);
    int64_t n = s->len;
    xm_release(s);
    return n;
}

int64_t xm_buf_is_buffer(void *p) {
    if (!p) return 0;
    XmTypeInfo *ti = ((XmHeader *)p)->ti;
    return ti == &xm_ti_buffer;
}
