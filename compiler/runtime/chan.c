/* Go-style channels. Values are stored in 16-byte slots. */

typedef struct XmChanWait {
    pthread_cond_t cv;
    int ready;
    int closed_recv;
    char slot[16];
    struct XmChanWait *next;
} XmChanWait;

typedef struct XmChan {
    XmHeader h;
    pthread_mutex_t mu;
    int64_t elem_size;
    int64_t elem_ref;
    int64_t cap;
    int64_t len;
    int64_t head;
    char *buf;
    int closed;
    XmChanWait *sendq;
    XmChanWait *recvq;
} XmChan;

static void xm_chan_dtor(void *p) {
    XmChan *c = (XmChan *)p;
    if (c->elem_ref && c->buf) {
        for (int64_t i = 0; i < c->len; i++) {
            int64_t idx = (c->head + i) % (c->cap ? c->cap : 1);
            void *v = *(void **)(c->buf + idx * 16);
            xm_release(v);
        }
    }
    free(c->buf);
    pthread_mutex_destroy(&c->mu);
}

XmTypeInfo xm_ti_chan = {
    "chan", XM_TYPE_CHAN, XM_KIND_BUILTIN, -1, NULL, 0, xm_chan_dtor, NULL, 0
};

XmChan *xm_chan_make(int64_t elem_size, int64_t elem_ref, int64_t cap) {
    if (cap < 0) xm_fatal("negative channel capacity");
    XmChan *c = (XmChan *)xm_alloc((int64_t)sizeof(XmChan), &xm_ti_chan);
    pthread_mutex_init(&c->mu, NULL);
    c->elem_size = elem_size > 0 ? elem_size : 8;
    c->elem_ref = elem_ref ? 1 : 0;
    c->cap = cap;
    if (cap > 0) {
        c->buf = (char *)calloc((size_t)cap, 16);
        if (!c->buf) xm_fatal("out of memory");
    }
    return c;
}

static void xm_slot_copy(char *dst, const void *src, XmChan *c) {
    memset(dst, 0, 16);
    memcpy(dst, src, (size_t)(c->elem_size > 16 ? 16 : c->elem_size));
    if (c->elem_ref) xm_retain(*(void **)dst);
}

static void xm_slot_take(void *dst, char *src, XmChan *c) {
    memcpy(dst, src, (size_t)(c->elem_size > 16 ? 16 : c->elem_size));
}

static void xm_wait_enqueue(XmChanWait **q, XmChanWait *w) {
    w->next = NULL;
    if (!*q) { *q = w; return; }
    XmChanWait *p = *q;
    while (p->next) p = p->next;
    p->next = w;
}

static XmChanWait *xm_wait_dequeue(XmChanWait **q) {
    XmChanWait *w = *q;
    if (w) *q = w->next;
    return w;
}

void xm_chan_send(XmChan *c, const void *val) {
    if (!c) {
        xm_park_begin();
        pthread_mutex_t mu = PTHREAD_MUTEX_INITIALIZER;
        pthread_cond_t cv = PTHREAD_COND_INITIALIZER;
        pthread_mutex_lock(&mu);
        for (;;) pthread_cond_wait(&cv, &mu);
    }
    pthread_mutex_lock(&c->mu);
    if (c->closed) {
        pthread_mutex_unlock(&c->mu);
        xm_fatal("send on closed channel");
    }
    XmChanWait *rw = xm_wait_dequeue(&c->recvq);
    if (rw) {
        xm_slot_copy(rw->slot, val, c);
        rw->ready = 1;
        pthread_cond_signal(&rw->cv);
        pthread_mutex_unlock(&c->mu);
        return;
    }
    if (c->cap > 0 && c->len < c->cap) {
        int64_t idx = (c->head + c->len) % c->cap;
        xm_slot_copy(c->buf + idx * 16, val, c);
        c->len++;
        pthread_mutex_unlock(&c->mu);
        return;
    }
    XmChanWait w;
    pthread_cond_init(&w.cv, NULL);
    w.ready = 0;
    xm_slot_copy(w.slot, val, c);
    xm_wait_enqueue(&c->sendq, &w);
    xm_park_begin();
    while (!w.ready) pthread_cond_wait(&w.cv, &c->mu);
    pthread_mutex_unlock(&c->mu);
    pthread_cond_destroy(&w.cv);
    xm_park_end();
}

int64_t xm_chan_recv(XmChan *c, void *out) {
    if (out) memset(out, 0, 16);
    if (!c) {
        xm_park_begin();
        pthread_mutex_t mu = PTHREAD_MUTEX_INITIALIZER;
        pthread_cond_t cv = PTHREAD_COND_INITIALIZER;
        pthread_mutex_lock(&mu);
        for (;;) pthread_cond_wait(&cv, &mu);
    }
    pthread_mutex_lock(&c->mu);
    if (c->len > 0) {
        char *slot = c->buf + c->head * 16;
        xm_slot_take(out, slot, c);
        if (c->elem_ref) xm_release(*(void **)slot);
        c->head = (c->head + 1) % c->cap;
        c->len--;
        XmChanWait *sw = xm_wait_dequeue(&c->sendq);
        if (sw) {
            int64_t idx = (c->head + c->len) % c->cap;
            memcpy(c->buf + idx * 16, sw->slot, 16);
            c->len++;
            sw->ready = 1;
            pthread_cond_signal(&sw->cv);
        }
        pthread_mutex_unlock(&c->mu);
        return 1;
    }
    XmChanWait *sw = xm_wait_dequeue(&c->sendq);
    if (sw) {
        xm_slot_take(out, sw->slot, c);
        sw->ready = 1;
        pthread_cond_signal(&sw->cv);
        pthread_mutex_unlock(&c->mu);
        return 1;
    }
    if (c->closed) {
        pthread_mutex_unlock(&c->mu);
        return 0;
    }
    XmChanWait w;
    pthread_cond_init(&w.cv, NULL);
    w.ready = 0;
    w.closed_recv = 0;
    xm_wait_enqueue(&c->recvq, &w);
    xm_park_begin();
    while (!w.ready) pthread_cond_wait(&w.cv, &c->mu);
    pthread_mutex_unlock(&c->mu);
    xm_slot_take(out, w.slot, c);
    pthread_cond_destroy(&w.cv);
    xm_park_end();
    return w.closed_recv ? 0 : 1;
}

void xm_chan_close(XmChan *c) {
    if (!c) xm_fatal("close of nil channel");
    pthread_mutex_lock(&c->mu);
    if (c->closed) {
        pthread_mutex_unlock(&c->mu);
        xm_fatal("close of closed channel");
    }
    c->closed = 1;
    XmChanWait *w = c->recvq;
    c->recvq = NULL;
    while (w) {
        memset(w->slot, 0, 16);
        w->ready = 1;
        w->closed_recv = 1;
        pthread_cond_signal(&w->cv);
        w = w->next;
    }
    w = c->sendq;
    c->sendq = NULL;
    pthread_mutex_unlock(&c->mu);
    if (w) xm_fatal("send on closed channel");
}

int64_t xm_chan_len(XmChan *c) {
    if (!c) return 0;
    pthread_mutex_lock(&c->mu);
    int64_t n = c->len;
    pthread_mutex_unlock(&c->mu);
    return n;
}

int64_t xm_chan_cap(XmChan *c) {
    if (!c) return 0;
    return c->cap;
}

int64_t xm_chan_try_recv(XmChan *c, void *out) {
    if (out) memset(out, 0, 16);
    if (!c) return -1;
    pthread_mutex_lock(&c->mu);
    if (c->len > 0 || c->recvq == NULL && c->sendq) {
        /* handled below */
    }
    if (c->len > 0) {
        char *slot = c->buf + c->head * 16;
        xm_slot_take(out, slot, c);
        if (c->elem_ref) xm_release(*(void **)slot);
        c->head = (c->head + 1) % c->cap;
        c->len--;
        pthread_mutex_unlock(&c->mu);
        return 1;
    }
    XmChanWait *sw = c->sendq;
    if (sw) {
        c->sendq = sw->next;
        xm_slot_take(out, sw->slot, c);
        sw->ready = 1;
        pthread_cond_signal(&sw->cv);
        pthread_mutex_unlock(&c->mu);
        return 1;
    }
    if (c->closed) {
        pthread_mutex_unlock(&c->mu);
        return 0;
    }
    pthread_mutex_unlock(&c->mu);
    return -1;
}

int64_t xm_chan_try_send(XmChan *c, const void *val) {
    if (!c) return -1;
    pthread_mutex_lock(&c->mu);
    if (c->closed) {
        pthread_mutex_unlock(&c->mu);
        xm_fatal("send on closed channel");
    }
    XmChanWait *rw = c->recvq;
    if (rw) {
        c->recvq = rw->next;
        xm_slot_copy(rw->slot, val, c);
        rw->ready = 1;
        pthread_cond_signal(&rw->cv);
        pthread_mutex_unlock(&c->mu);
        return 1;
    }
    if (c->cap > 0 && c->len < c->cap) {
        int64_t idx = (c->head + c->len) % c->cap;
        xm_slot_copy(c->buf + idx * 16, val, c);
        c->len++;
        pthread_mutex_unlock(&c->mu);
        return 1;
    }
    pthread_mutex_unlock(&c->mu);
    return -1;
}

void xm_chan_select_park(void) {
    xm_park_begin();
    pthread_mutex_t mu = PTHREAD_MUTEX_INITIALIZER;
    pthread_cond_t cv = PTHREAD_COND_INITIALIZER;
    pthread_mutex_lock(&mu);
    for (;;) pthread_cond_wait(&cv, &mu);
}

int64_t xm_chan_select(int64_t n, void **chans, int64_t *ops, void **vals, int64_t *oks, int64_t has_default) {
    if (n <= 0) {
        if (has_default) return -1;
        xm_park_begin();
        pthread_mutex_t mu = PTHREAD_MUTEX_INITIALIZER;
        pthread_cond_t cv = PTHREAD_COND_INITIALIZER;
        pthread_mutex_lock(&mu);
        for (;;) pthread_cond_wait(&cv, &mu);
    }
    for (;;) {
        int64_t ready[64];
        int64_t nr = 0;
        if (n > 64) n = 64;
        for (int64_t i = 0; i < n; i++) {
            XmChan *c = (XmChan *)chans[i];
            int64_t r = ops[i] == 0 ? xm_chan_try_recv(c, vals[i]) : xm_chan_try_send(c, vals[i]);
            if (r >= 0) {
                if (ops[i] == 0 && oks) oks[i] = r;
                ready[nr++] = i;
            }
        }
        if (nr > 0) {
            return ready[(int64_t)(rand() % (int)nr)];
        }
        if (has_default) return -1;
        /* Park briefly then retry; channel ops wake via cond internally only for blocking ops. */
        usleep(200);
    }
}
