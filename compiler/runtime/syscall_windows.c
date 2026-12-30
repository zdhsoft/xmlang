/* Windows docking reserved. Go uses Handle + WriteFile/ReadFile, not Unix fds. */

#include "runtime.h"

int xm_stdin_fd(void) { return 0; }
int xm_stdout_fd(void) { return 1; }
int xm_stderr_fd(void) { return 2; }

const char *xm_stdin_name(void) { return "CONIN$"; }
const char *xm_stdout_name(void) { return "CONOUT$"; }
const char *xm_stderr_name(void) { return "CONERR$"; }

int xm_write(int fd, const char *data, int len, int offset) {
    (void)fd;
    (void)data;
    (void)len;
    (void)offset;
    return -1;
}

int xm_read(int fd, char *buf, int max_bytes) {
    (void)fd;
    (void)buf;
    (void)max_bytes;
    return -1;
}

int xm_isatty(int fd) {
    (void)fd;
    return 0;
}

void xm_exit(int code) {
    (void)code;
}
