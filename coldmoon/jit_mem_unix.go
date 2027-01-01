//go:build (darwin || linux) && arm64 && !race

package coldmoon

import (
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

// execCodeBuf owns a page-aligned W^X executable memory region allocated via
// mmap(PROT_READ|PROT_WRITE) -> copy -> mprotect(PROT_READ|PROT_EXEC).
type execCodeBuf struct {
	mem  []byte
	addr uintptr
	size int
}

func allocExecCode(code []byte) (*execCodeBuf, error) {
	pageSize := os.Getpagesize()
	allocSize := (len(code) + pageSize - 1) &^ (pageSize - 1)
	if allocSize == 0 {
		allocSize = pageSize
	}
	mem, err := unix.Mmap(-1, 0, allocSize, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_PRIVATE|unix.MAP_ANON)
	if err != nil {
		return nil, err
	}
	copy(mem, code)
	if err := unix.Mprotect(mem, unix.PROT_READ|unix.PROT_EXEC); err != nil {
		_ = unix.Munmap(mem)
		return nil, err
	}
	addr := uintptr(unsafe.Pointer(&mem[0]))
	jitFlushICache(addr, uintptr(len(code)))
	buf := &execCodeBuf{
		mem:  mem,
		addr: addr,
		size: allocSize,
	}
	runtime.AddCleanup(buf, func(m []byte) {
		_ = unix.Munmap(m)
	}, mem)
	return buf, nil
}
