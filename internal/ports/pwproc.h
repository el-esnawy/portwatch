// Flat C accessors over macOS libproc.
//
// The kernel structs in <sys/proc_info.h> lean on unions (socket_info.soi_proto),
// which cgo flattens into opaque byte arrays. Doing the field access here in real
// C and handing Go a flat struct keeps the Go side honest and portable across
// SDK revisions.
#ifndef PORTWATCH_LIBPROC_H
#define PORTWATCH_LIBPROC_H

#include <stdint.h>

#define PW_ADDR_LEN 46
#define PW_COMM_LEN 64

#define PW_PROTO_TCP 6
#define PW_PROTO_UDP 17

typedef struct {
	int32_t  pid;
	int32_t  proto;   // PW_PROTO_TCP or PW_PROTO_UDP
	int32_t  family;  // 4 or 6
	int32_t  lport;   // host byte order
	char     laddr[PW_ADDR_LEN];
} pw_sock;

typedef struct {
	int32_t  ppid;
	uint32_t uid;
	uint64_t rss;        // bytes
	uint64_t vsize;      // bytes
	uint64_t cpu_ns;     // user + system, nanoseconds
	uint64_t start_sec;  // unix seconds
	int32_t  threads;
	char     comm[PW_COMM_LEN];
} pw_proc;

// Returns number of pids written, or -1 on error.
int pw_list_pids(int32_t *out, int cap);

// Returns number of sockets written, or -1 if the process could not be
// inspected (commonly EPERM for processes owned by another user).
int pw_pid_sockets(int32_t pid, pw_sock *out, int cap, int include_udp);

// Returns 0 on success, -1 on error.
int pw_proc_info(int32_t pid, pw_proc *out);

// Returns length written (excluding NUL), or -1 on error.
int pw_proc_path(int32_t pid, char *buf, int cap);

// Fills buf with the raw KERN_PROCARGS2 blob. Returns bytes written, or -1.
int pw_proc_args(int32_t pid, char *buf, int cap);

// Total physical memory in bytes, or 0 on error.
uint64_t pw_total_memory(void);

#endif // PORTWATCH_LIBPROC_H
