/* Fiber scheduler: N concurrency slots (CPU cores), one OS thread per fiber. Included from runtime.c. */

#include <sched.h>

typedef void (*XmFiberThunk)(void *promise, void *pack);

typedef struct XmFiberWaiter {
    pthread_cond_t *cv;
    struct XmFiberWaiter *next;
} XmFiberWaiter;

static pthread_mutex_t xm_sched_mu = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t xm_sched_cv = PTHREAD_COND_INITIALIZER;
static int64_t xm_live_fibers = 0;
static int xm_worker_count = 0;
static int xm_sched_started = 0;
static int xm_slots_inited = 0;
static volatile int xm_slot_used = 0;

static _Thread_local int xm_tls_is_fiber = 0;
static _Thread_local pthread_cond_t xm_tls_wait_cv;
static _Thread_local int xm_tls_wait_cv_inited = 0;

static void xm_ensure_wait_cv(void) {
    if (!xm_tls_wait_cv_inited) {
        pthread_cond_init(&xm_tls_wait_cv, NULL);
        xm_tls_wait_cv_inited = 1;
    }
}

static void xm_slot_acquire(void) {
    pthread_mutex_lock(&xm_sched_mu);
    while (xm_slot_used >= xm_worker_count) {
        pthread_cond_wait(&xm_sched_cv, &xm_sched_mu);
    }
    xm_slot_used++;
    pthread_mutex_unlock(&xm_sched_mu);
}

static void xm_slot_release(void) {
    pthread_mutex_lock(&xm_sched_mu);
    if (xm_slot_used > 0) xm_slot_used--;
    pthread_cond_broadcast(&xm_sched_cv);
    pthread_mutex_unlock(&xm_sched_mu);
}

void xm_sched_init(void) {
    pthread_mutex_lock(&xm_sched_mu);
    if (xm_sched_started) {
        pthread_mutex_unlock(&xm_sched_mu);
        return;
    }
    long n = sysconf(_SC_NPROCESSORS_ONLN);
    if (n < 1) n = 1;
    xm_worker_count = (int)n;
    xm_slot_used = 0;
    xm_slots_inited = 1;
    xm_sched_started = 1;
    pthread_mutex_unlock(&xm_sched_mu);
}

typedef struct XmFiberStart {
    XmFiberThunk thunk;
    void *promise;
    void *pack;
} XmFiberStart;

static void *xm_fiber_thread(void *arg) {
    XmFiberStart *st = (XmFiberStart *)arg;
    XmFiberThunk thunk = st->thunk;
    void *promise = st->promise;
    void *pack = st->pack;
    free(st);
    xm_tls_is_fiber = 1;
    xm_ensure_wait_cv();
    xm_slot_acquire();
    if (thunk) thunk(promise, pack);
    xm_slot_release();
    if (promise) xm_release(promise);
    pthread_mutex_lock(&xm_sched_mu);
    xm_live_fibers--;
    pthread_cond_broadcast(&xm_sched_cv);
    pthread_mutex_unlock(&xm_sched_mu);
    return NULL;
}

void xm_fiber_spawn(void *thunk, void *promise, void *pack) {
    xm_sched_init();
    XmFiberStart *st = (XmFiberStart *)calloc(1, sizeof(XmFiberStart));
    if (!st) xm_fatal("out of memory");
    st->thunk = (XmFiberThunk)thunk;
    st->promise = promise;
    st->pack = pack;
    if (promise) xm_retain(promise);
    pthread_mutex_lock(&xm_sched_mu);
    xm_live_fibers++;
    pthread_mutex_unlock(&xm_sched_mu);
    pthread_t th;
    pthread_attr_t attr;
    pthread_attr_init(&attr);
    pthread_attr_setdetachstate(&attr, PTHREAD_CREATE_DETACHED);
    if (pthread_create(&th, &attr, xm_fiber_thread, st) != 0) {
        pthread_attr_destroy(&attr);
        xm_fatal("failed to start fiber");
    }
    pthread_attr_destroy(&attr);
}

void xm_fiber_yield(void) {
    if (!xm_tls_is_fiber) {
        sched_yield();
        return;
    }
    xm_slot_release();
    sched_yield();
    xm_slot_acquire();
}

void xm_promise_wait(void *promise) {
    if (!promise) return;
    XmPromise *p = (XmPromise *)promise;
    pthread_mutex_lock(&xm_sched_mu);
    if (p->state != 0) {
        pthread_mutex_unlock(&xm_sched_mu);
        return;
    }
    if (xm_tls_is_fiber) {
        xm_ensure_wait_cv();
        XmFiberWaiter *w = (XmFiberWaiter *)calloc(1, sizeof(XmFiberWaiter));
        if (!w) xm_fatal("out of memory");
        w->cv = &xm_tls_wait_cv;
        w->next = (XmFiberWaiter *)p->waiters;
        p->waiters = w;
        pthread_mutex_unlock(&xm_sched_mu);
        xm_slot_release();
        pthread_mutex_lock(&xm_sched_mu);
        while (p->state == 0) {
            pthread_cond_wait(&xm_tls_wait_cv, &xm_sched_mu);
        }
        pthread_mutex_unlock(&xm_sched_mu);
        xm_slot_acquire();
        return;
    }
    while (p->state == 0) {
        pthread_cond_wait(&xm_sched_cv, &xm_sched_mu);
    }
    pthread_mutex_unlock(&xm_sched_mu);
}

void xm_promise_wake(void *promise) {
    if (!promise) return;
    XmPromise *p = (XmPromise *)promise;
    pthread_mutex_lock(&xm_sched_mu);
    XmFiberWaiter *w = (XmFiberWaiter *)p->waiters;
    p->waiters = NULL;
    while (w) {
        XmFiberWaiter *next = w->next;
        if (w->cv) pthread_cond_broadcast(w->cv);
        free(w);
        w = next;
    }
    pthread_cond_broadcast(&xm_sched_cv);
    pthread_mutex_unlock(&xm_sched_mu);
}

void xm_sched_drain(void) {
    pthread_mutex_lock(&xm_sched_mu);
    while (xm_live_fibers > 0) {
        pthread_cond_wait(&xm_sched_cv, &xm_sched_mu);
    }
    pthread_mutex_unlock(&xm_sched_mu);
}

void xm_sched_lock(void) { pthread_mutex_lock(&xm_sched_mu); }
void xm_sched_unlock(void) { pthread_mutex_unlock(&xm_sched_mu); }
