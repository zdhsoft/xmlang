#ifndef XMCPP_RUNTIME_H
#define XMCPP_RUNTIME_H

/* Thin OS docking layer. langlib talks to these symbols, matching Go's syscall boundary. */

int xm_stdin_fd(void);
int xm_stdout_fd(void);
int xm_stderr_fd(void);

/* Return bytes transferred, or -errno on failure. */
int xm_write(int fd, const char *data, int len, int offset);
int xm_read(int fd, char *buf, int max_bytes);
int xm_isatty(int fd);
void xm_exit(int code);

const char *xm_stdin_name(void);
const char *xm_stdout_name(void);
const char *xm_stderr_name(void);

#endif
