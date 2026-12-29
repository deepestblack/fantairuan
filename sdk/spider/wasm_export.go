//go:build wasip1

package spider

import "unsafe"

var allocKeep [][]byte

var (
	capabilityIn  []byte
	capabilityOut []byte
)

//go:wasmimport tvmax capability
func hostCapability(inPtr, inLen, outPtr, outCap uint32) uint32

func wasmMemPtr(buf []byte) uint32 {
	if len(buf) == 0 {
		return 0
	}
	return uint32(uintptr(unsafe.Pointer(&buf[0])))
}

//go:wasmexport alloc
func wasmAlloc(n uint32) uint32 {
	if n == 0 {
		return 0
	}
	buf := make([]byte, n)
	allocKeep = append(allocKeep, buf)
	return wasmMemPtr(buf)
}

//go:wasmexport invoke
func wasmInvoke(inPtr, inLen, outPtr, outCap uint32) uint32 {
	var request []byte
	if inLen > 0 {
		request = unsafe.Slice((*byte)(unsafe.Pointer(uintptr(inPtr))), inLen)
	}
	var output []byte
	if outCap > 0 {
		output = unsafe.Slice((*byte)(unsafe.Pointer(uintptr(outPtr))), outCap)
	}
	response := dispatchWASM(request, int(outCap))
	if response == nil || len(response) > len(output) {
		return 0
	}
	return uint32(copy(output, response))
}

func init() {
	hostCapabilityInvoke = func(request []byte) []byte {
		if len(request) > wasmCapabilityBufferBytes {
			return nil
		}
		if !ensureCapabilityBuffer(&capabilityIn, len(request)) {
			return nil
		}
		copy(capabilityIn, request)
		if !ensureCapabilityBuffer(&capabilityOut, wasmCapabilityInitialBytes) {
			return nil
		}
		for {
			n := hostCapability(
				wasmMemPtr(capabilityIn), uint32(len(request)),
				wasmMemPtr(capabilityOut), uint32(len(capabilityOut)),
			)
			if n == 0 {
				return nil
			}
			if int(n) <= len(capabilityOut) {
				response := make([]byte, n)
				copy(response, capabilityOut[:n])
				return response
			}
			if !ensureCapabilityBuffer(&capabilityOut, int(n)) {
				return nil
			}
		}
	}
}
