#include "runtime.h"

#include <stdio.h>
#include <string.h>

static int fail(const char *msg) {
    fprintf(stderr, "FAIL: %s\n", msg);
    return 1;
}

int main(void) {
    if (xm_stdin_fd() != 0 || xm_stdout_fd() != 1 || xm_stderr_fd() != 2) {
        return fail("standard fds");
    }
    if (strcmp(xm_stdout_name(), "/dev/stdout") != 0) {
        return fail("stdout name");
    }

    const char *msg = "darwin-console-ok\n";
    int n = xm_write(xm_stdout_fd(), msg, (int)strlen(msg), 0);
    if (n != (int)strlen(msg)) {
        return fail("write stdout");
    }

    n = xm_write(xm_stdout_fd(), "abcdef", 6, 3);
    if (n != 3) {
        return fail("write offset");
    }
    n = xm_write(xm_stdout_fd(), "\n", 1, 0);
    if (n != 1) {
        return fail("write newline");
    }

    /* Redirected test stdin is typically not a tty. */
    (void)xm_isatty(xm_stdin_fd());
    return 0;
}
