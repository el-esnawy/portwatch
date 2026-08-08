#include "pwproc.h"

#include <stdlib.h>
#include <string.h>
#include <libproc.h>
#include <sys/proc_info.h>
#include <sys/sysctl.h>
#include <sys/socket.h>
#include <netinet/in.h>
#include <arpa/inet.h>

int pw_list_pids(int32_t *out, int cap) {
	int n = proc_listpids(PROC_ALL_PIDS, 0, out, (int)(cap * sizeof(int32_t)));
	if (n <= 0) {
		return -1;
	}
	return n / (int)sizeof(int32_t);
}

int pw_pid_sockets(int32_t pid, pw_sock *out, int cap, int include_udp) {
	int need = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, NULL, 0);
	if (need <= 0) {
		return -1;
	}
	// Pad: the fd table can grow between sizing and reading.
	int bufsz = need + (int)(32 * sizeof(struct proc_fdinfo));
	struct proc_fdinfo *fds = (struct proc_fdinfo *)malloc((size_t)bufsz);
	if (fds == NULL) {
		return -1;
	}

	int got = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, fds, bufsz);
	if (got <= 0) {
		free(fds);
		return -1;
	}

	int nfds = got / (int)sizeof(struct proc_fdinfo);
	int found = 0;

	for (int i = 0; i < nfds && found < cap; i++) {
		if (fds[i].proc_fdtype != PROX_FDTYPE_SOCKET) {
			continue;
		}

		struct socket_fdinfo si;
		int r = proc_pidfdinfo(pid, fds[i].proc_fd, PROC_PIDFDSOCKETINFO, &si, sizeof(si));
		if (r < (int)sizeof(si)) {
			continue;
		}

		const struct in_sockinfo *ini = NULL;
		int proto = 0;

		if (si.psi.soi_kind == SOCKINFO_TCP) {
			// Only sockets actually accepting connections count as an open port.
			if (si.psi.soi_proto.pri_tcp.tcpsi_state != TSI_S_LISTEN) {
				continue;
			}
			ini = &si.psi.soi_proto.pri_tcp.tcpsi_ini;
			proto = PW_PROTO_TCP;
		} else if (si.psi.soi_kind == SOCKINFO_IN) {
			if (!include_udp || si.psi.soi_protocol != IPPROTO_UDP) {
				continue;
			}
			ini = &si.psi.soi_proto.pri_in;
			proto = PW_PROTO_UDP;
		} else {
			continue;
		}

		int lport = (int)ntohs((uint16_t)(ini->insi_lport & 0xffff));
		if (lport == 0) {
			continue;
		}

		pw_sock *s = &out[found];
		memset(s, 0, sizeof(*s));
		s->pid = pid;
		s->proto = proto;
		s->lport = lport;

		if (ini->insi_vflag & INI_IPV6) {
			s->family = 6;
			if (inet_ntop(AF_INET6, &ini->insi_laddr.ina_6, s->laddr, PW_ADDR_LEN) == NULL) {
				strncpy(s->laddr, "::", PW_ADDR_LEN - 1);
			}
		} else {
			s->family = 4;
			if (inet_ntop(AF_INET, &ini->insi_laddr.ina_46.i46a_addr4, s->laddr, PW_ADDR_LEN) == NULL) {
				strncpy(s->laddr, "0.0.0.0", PW_ADDR_LEN - 1);
			}
		}

		found++;
	}

	free(fds);
	return found;
}

int pw_proc_info(int32_t pid, pw_proc *out) {
	struct proc_taskallinfo ti;
	int r = proc_pidinfo(pid, PROC_PIDTASKALLINFO, 0, &ti, sizeof(ti));
	if (r < (int)sizeof(ti)) {
		return -1;
	}

	memset(out, 0, sizeof(*out));
	out->ppid = (int32_t)ti.pbsd.pbi_ppid;
	out->uid = (uint32_t)ti.pbsd.pbi_uid;
	out->rss = ti.ptinfo.pti_resident_size;
	out->vsize = ti.ptinfo.pti_virtual_size;
	out->cpu_ns = ti.ptinfo.pti_total_user + ti.ptinfo.pti_total_system;
	out->start_sec = ti.pbsd.pbi_start_tvsec;
	out->threads = ti.ptinfo.pti_threadnum;
	strncpy(out->comm, ti.pbsd.pbi_name, PW_COMM_LEN - 1);
	if (out->comm[0] == '\0') {
		// pbi_name is empty for some kernel-adjacent processes; pbi_comm is
		// always populated but capped at MAXCOMLEN.
		strncpy(out->comm, ti.pbsd.pbi_comm, PW_COMM_LEN - 1);
	}
	return 0;
}

int pw_proc_path(int32_t pid, char *buf, int cap) {
	int n = proc_pidpath(pid, buf, (uint32_t)cap);
	if (n <= 0) {
		return -1;
	}
	return n;
}

int pw_proc_args(int32_t pid, char *buf, int cap) {
	int mib[3] = {CTL_KERN, KERN_PROCARGS2, (int)pid};
	size_t sz = (size_t)cap;
	if (sysctl(mib, 3, buf, &sz, NULL, 0) != 0) {
		return -1;
	}
	return (int)sz;
}

uint64_t pw_total_memory(void) {
	int mib[2] = {CTL_HW, HW_MEMSIZE};
	uint64_t mem = 0;
	size_t sz = sizeof(mem);
	if (sysctl(mib, 2, &mem, &sz, NULL, 0) != 0) {
		return 0;
	}
	return mem;
}
