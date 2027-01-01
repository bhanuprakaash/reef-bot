package backup_test

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

// bound runs do where file modes hold. Root, as in a container, reads and writes past them until the
// thread gives that up.
func bound(t *testing.T, do func()) {
	t.Helper()
	header := struct {
		version uint32
		pid     int32
	}{version: 0x20080522} // _LINUX_CAPABILITY_VERSION_3
	var data [2]struct{ effective, permitted, inheritable uint32 }
	var errno syscall.Errno
	done := make(chan struct{})
	go func() {
		defer close(done)
		// Capabilities are a thread's: never unlocked, this one ends with the goroutine.
		runtime.LockOSThread()
		h, d := uintptr(unsafe.Pointer(&header)), uintptr(unsafe.Pointer(&data))
		if _, _, errno = syscall.RawSyscall(syscall.SYS_CAPGET, h, d, 0); errno != 0 {
			return
		}
		data[0].effective &^= 1<<1 | 1<<2 // CAP_DAC_OVERRIDE, CAP_DAC_READ_SEARCH
		if _, _, errno = syscall.RawSyscall(syscall.SYS_CAPSET, h, d, 0); errno != 0 {
			return
		}
		do()
	}()
	<-done
	if errno != 0 {
		t.Fatalf("give up reading past file modes: %v", errno)
	}
}
