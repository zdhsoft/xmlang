/* macOS docking layer, modeled on Go:
 *   os.File -> syscall.Write/Read -> libSystem write/read/isatty/exit
 * Darwin's stable ABI is libSystem.B.dylib, not raw SVC numbers.
 */

#include "runtime.h"

#include <errno.h>
#include <stdlib.h>
#include <unistd.h>

int xm_stdin_fd(void) { return STDIN_FILENO; }
int xm_stdout_fd(void) { return STDOUT_FILENO; }
int xm_stderr_fd(void) { return STDERR_FILENO; }

const char *xm_stdin_name(void) { return "/dev/stdin"; }
const char *xm_stdout_name(void) { return "/dev/stdout"; }
const char *xm_stderr_name(void) { return "/dev/stderr"; }

int xm_write(int fd, const char *data, int len, int offset) {
    if (data == NULL || len < 0 || offset < 0 || offset > len) {
        return -EINVAL;
    }
    if (offset == len) {
        return 0;
    }
    for (;;) {
        ssize_t n = write(fd, data + offset, (size_t)(len - offset));
        if (n >= 0) {
            return (int)n;
        }
        if (errno == EINTR) {
            continue;
        }
        return -errno;
    }
}

int xm_read(int fd, char *buf, int max_bytes) {
    if (buf == NULL || max_bytes <= 0) {
        return -EINVAL;
    }
    for (;;) {
        ssize_t n = read(fd, buf, (size_t)max_bytes);
        if (n >= 0) {
            return (int)n;
        }
        if (errno == EINTR) {
            continue;
        }
        return -errno;
    }
}

int xm_isatty(int fd) {
    return isatty(fd) ? 1 : 0;
}

void xm_exit(int code) {
    exit(code);
}
