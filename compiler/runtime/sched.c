/* Go-style scheduler: GOMAXPROCS, main thread first, extra threads on demand. */

#include <sched.h>
#include <unistd.h>

typedef void (*XmGoThunk)(void *pack);

typedef struct XmG {
    XmGoThunk thunk;
    void *pack;
    struct XmG *next;
} XmG;

static pthread_mutex_t xm_sched_mu = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t xm_sched_cv = PTHREAD_COND_INITIALIZER;
static int xm_gomaxprocs = 0;
static int xm_running = 0;
static int xm_threads = 1;
static int xm_idle_ms = 0;
static int xm_sched_ready = 0;
static XmG *xm_runq = NULL;
static XmG *xm_runq_tail = NULL;
static int64_t xm_live_gs = 0;

static int xm_cpu_count(void) {
    long n = sysconf(_SC_NPROCESSORS_ONLN);
    if (n < 1) n = 1;
    return (int)n;
}

static int xm_default_gomaxprocs(void) {
    int n = xm_cpu_count();
    if (n >= 2) return n;
    return n < 1 ? 1 : n;
}

void xm_sched_init(void) {
    pthread_mutex_lock(&xm_sched_mu);
    if (xm_sched_ready) {
        pthread_mutex_unlock(&xm_sched_mu);
        return;
    }
    const char *env = getenv("GOMAXPROCS");
    int n = 0;
    if (env && env[0]) n = atoi(env);
    if (n < 1) n = xm_default_gomaxprocs();
    xm_gomaxprocs = n;
    xm_running = 1; /* main goroutine occupies one slot */
    xm_threads = 1;
    xm_sched_ready = 1;
    pthread_mutex_unlock(&xm_sched_mu);
}

int64_t xm_gomaxprocs_get(void) {
    xm_sched_init();
    return xm_gomaxprocs;
}

static void xm_slot_acquire(void) {
    pthread_mutex_lock(&xm_sched_mu);
    while (xm_running >= xm_gomaxprocs) {
        pthread_cond_wait(&xm_sched_cv, &xm_sched_mu);
    }
    xm_running++;
    pthread_mutex_unlock(&xm_sched_mu);
}

static void xm_slot_release(void) {
    pthread_mutex_lock(&xm_sched_mu);
    if (xm_running > 0) xm_running--;
    pthread_cond_broadcast(&xm_sched_cv);
    pthread_mutex_unlock(&xm_sched_mu);
}

void xm_park_begin(void) { xm_slot_release(); }
void xm_park_end(void) { xm_slot_acquire(); }

static void *xm_g_thread(void *arg) {
    (void)arg;
    for (;;) {
        XmG *g = NULL;
        pthread_mutex_lock(&xm_sched_mu);
        while (!xm_runq) {
            pthread_cond_wait(&xm_sched_cv, &xm_sched_mu);
        }
        g = xm_runq;
        xm_runq = g->next;
        if (!xm_runq) xm_runq_tail = NULL;
        pthread_mutex_unlock(&xm_sched_mu);
        xm_slot_acquire();
        if (g->thunk) g->thunk(g->pack);
        xm_slot_release();
        free(g);
        pthread_mutex_lock(&xm_sched_mu);
        xm_live_gs--;
        pthread_cond_broadcast(&xm_sched_cv);
        pthread_mutex_unlock(&xm_sched_mu);
    }
    return NULL;
}

static void xm_ensure_worker(void) {
    pthread_mutex_lock(&xm_sched_mu);
    if (xm_threads < 10000 && xm_idle_ms < xm_gomaxprocs) {
        pthread_t th;
        pthread_attr_t attr;
        pthread_attr_init(&attr);
        pthread_attr_setdetachstate(&attr, PTHREAD_CREATE_DETACHED);
        if (pthread_create(&th, &attr, xm_g_thread, NULL) == 0) {
            xm_threads++;
        }
        pthread_attr_destroy(&attr);
    }
    pthread_mutex_unlock(&xm_sched_mu);
}

void xm_go_spawn(void *thunk, void *pack) {
    xm_sched_init();
    XmG *g = (XmG *)calloc(1, sizeof(XmG));
    if (!g) xm_fatal("out of memory");
    g->thunk = (XmGoThunk)thunk;
    g->pack = pack;
    pthread_mutex_lock(&xm_sched_mu);
    if (xm_runq_tail) xm_runq_tail->next = g;
    else xm_runq = g;
    xm_runq_tail = g;
    xm_live_gs++;
    pthread_cond_broadcast(&xm_sched_cv);
    pthread_mutex_unlock(&xm_sched_mu);
    xm_ensure_worker();
}

void xm_sched_drain(void) {
    /* Spec: when main returns the process exits; remaining goroutines are not waited for. */
}

void xm_sched_lock(void) { pthread_mutex_lock(&xm_sched_mu); }
void xm_sched_unlock(void) { pthread_mutex_unlock(&xm_sched_mu); }

/* Leftover Promise/fiber ABI so older runtime helpers still link. */
void xm_fiber_spawn(void *thunk, void *promise, void *pack) {
    (void)thunk;
    (void)promise;
    (void)pack;
    xm_fatal("async/fiber runtime is removed; use go");
}

void xm_fiber_yield(void) { sched_yield(); }

typedef struct XmPromiseWaitObj {
    int64_t rc;
    void *typeinfo;
    int64_t state;
    void *value;
    void *error;
    void *waiters;
} XmPromiseWaitObj;

void xm_promise_wait(void *promise) {
    if (!promise) return;
    XmPromiseWaitObj *p = (XmPromiseWaitObj *)promise;
    pthread_mutex_lock(&xm_sched_mu);
    while (p->state == 0) {
        pthread_cond_wait(&xm_sched_cv, &xm_sched_mu);
    }
    pthread_mutex_unlock(&xm_sched_mu);
}

void xm_promise_wake(void *promise) {
    (void)promise;
    pthread_mutex_lock(&xm_sched_mu);
    pthread_cond_broadcast(&xm_sched_cv);
    pthread_mutex_unlock(&xm_sched_mu);
}
