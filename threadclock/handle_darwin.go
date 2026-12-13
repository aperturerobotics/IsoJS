//go:build darwin && cgo

package threadclock

/*
#include <mach/mach.h>
#include <mach/thread_info.h>
#include <pthread.h>
#include <stdint.h>

static kern_return_t tc_read_port(mach_port_t port, uint64_t *total_us) {
	thread_basic_info_data_t info;
	mach_msg_type_number_t count = THREAD_BASIC_INFO_COUNT;
	kern_return_t kr = thread_info(
		port,
		THREAD_BASIC_INFO,
		(thread_info_t)&info,
		&count
	);
	if (kr != KERN_SUCCESS) {
		return kr;
	}
	uint64_t user_us = (uint64_t)info.user_time.seconds * 1000000ULL + (uint64_t)info.user_time.microseconds;
	uint64_t sys_us  = (uint64_t)info.system_time.seconds * 1000000ULL + (uint64_t)info.system_time.microseconds;
	*total_us = user_us + sys_us;
	return KERN_SUCCESS;
}

static mach_port_t tc_clone_port(mach_port_t port) {
	if (port == MACH_PORT_NULL) {
		return MACH_PORT_NULL;
	}
	if (mach_port_mod_refs(mach_task_self(), port, MACH_PORT_RIGHT_SEND, 1) == KERN_SUCCESS) {
		return port;
	}
	if (mach_port_mod_refs(mach_task_self(), port, MACH_PORT_RIGHT_DEAD_NAME, 1) == KERN_SUCCESS) {
		return port;
	}
	return MACH_PORT_NULL;
}

static void tc_deallocate_port(mach_port_t port) {
	if (port != MACH_PORT_NULL) {
		mach_port_deallocate(mach_task_self(), port);
	}
}
*/
import "C"

import "time"

const measuresCPU = true

// Handle owns a Mach port reference for a thread (send right while alive,
// dead name once ended).
type Handle struct {
	port C.mach_port_t
}

func currentHandle() Handle {
	return Handle{port: C.mach_thread_self()}
}

func cloneHandle(h Handle) Handle {
	return Handle{port: C.tc_clone_port(h.port)}
}

func closeHandle(h *Handle) {
	if h.port != C.MACH_PORT_NULL {
		C.tc_deallocate_port(h.port)
		h.port = C.MACH_PORT_NULL
	}
}

func readPort(port C.mach_port_t) (time.Duration, bool) {
	// Read user + system microseconds from Mach THREAD_BASIC_INFO.
	var totalUS C.uint64_t
	if C.tc_read_port(port, &totalUS) != C.KERN_SUCCESS {
		return 0, false
	}
	return time.Duration(totalUS) * time.Microsecond, true
}

func readHandle(h Handle) time.Duration {
	if h.port == C.MACH_PORT_NULL {
		return 0
	}
	d, ok := readPort(h.port)
	if !ok {
		return 0
	}
	return d
}

func currentNow() (time.Duration, bool) {
	// pthread_mach_thread_np returns the calling thread's Mach port without
	// acquiring a new send right.
	port := C.pthread_mach_thread_np(C.pthread_self())
	return readPort(port)
}
