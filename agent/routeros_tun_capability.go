package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"sync/atomic"
	"syscall"
	"unsafe"
)

const (
	linuxTUNSetIFF = 0x400454ca
	linuxIFFTUN    = 0x0001
	linuxIFFNoPI   = 0x1000
)

var routerOSTUNProbeCounter atomic.Uint32

// routerOSTUNCapabilityProbe is a seam for deterministic policy tests. The
// production probe creates a temporary TUN interface and closes its file
// descriptor immediately, which removes the temporary interface.
var routerOSTUNCapabilityProbe = func() bool {
	return probeLinuxTUNDevice("/dev/net/tun")
}

// probeLinuxTUNDevice verifies more than the existence of the device node:
// opening it and successfully issuing TUNSETIFF proves that the container has
// the device access and kernel permission required by Mihomo's managed TUN.
func probeLinuxTUNDevice(path string) bool {
	device, err := os.OpenFile(path, os.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		return false
	}

	var request [40]byte // Linux ifreq on supported RouterOS x86_64/arm64 targets.
	name := []byte(fmt.Sprintf("s5mp%08x", uint32(os.Getpid())^routerOSTUNProbeCounter.Add(1)))
	copy(request[:16], name)
	binary.LittleEndian.PutUint16(request[16:18], linuxIFFTUN|linuxIFFNoPI)

	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		device.Fd(),
		uintptr(linuxTUNSetIFF),
		uintptr(unsafe.Pointer(&request[0])),
	)
	closeErr := device.Close()
	return errno == 0 && closeErr == nil
}
