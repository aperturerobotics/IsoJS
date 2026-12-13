//go:build darwin && cgo

package mobile

/*
#include <pthread.h>
#include <stdint.h>
#include <mach/mach.h>

static mach_port_t current_mach_thread(void) {
	return pthread_mach_thread_np(pthread_self());
}

static int read_mach_thread_cpu_us(mach_port_t port, uint64_t *out_us) {
	thread_basic_info_data_t info;
	mach_msg_type_number_t count = THREAD_BASIC_INFO_COUNT;
	kern_return_t kr = thread_info(
		port,
		THREAD_BASIC_INFO,
		(thread_info_t)&info,
		&count
	);
	if (kr != KERN_SUCCESS) {
		return 0;
	}
	uint64_t user_us = (uint64_t)info.user_time.seconds * 1000000ULL + (uint64_t)info.user_time.microseconds;
	uint64_t sys_us = (uint64_t)info.system_time.seconds * 1000000ULL + (uint64_t)info.system_time.microseconds;
	*out_us = user_us + sys_us;
	return 1;
}
*/
import "C"

import "time"

type threadClockHandle C.mach_port_t

func currentThreadClockHandle() threadClockHandle {
	return threadClockHandle(C.current_mach_thread())
}

func readThreadClockHandle(h threadClockHandle) time.Duration {
	var us C.uint64_t
	if C.read_mach_thread_cpu_us(C.mach_port_t(h), &us) == 0 {
		return 0
	}
	return time.Duration(us) * time.Microsecond
}
