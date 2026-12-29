package spider

// 能力调用的输入/输出缓冲按需扩容；常驻 16 MiB 会显著放大 WASM 解释器的
// 内存与 GC 压力。起始 1 MiB 覆盖典型 HTML 页（含 base64 膨胀）与
// batch 多页响应，避免每次能力调用都先溢出再扩容拷贝；更大响应仍倍增。
const (
	wasmCapabilityInitialBytes = 1 << 20
	wasmCapabilityBufferBytes  = 24 << 20
)

func ensureCapabilityBuffer(buf *[]byte, need int) bool {
	if need <= len(*buf) {
		return true
	}
	if need > wasmCapabilityBufferBytes {
		return false
	}
	size := len(*buf)
	if size == 0 {
		size = wasmCapabilityInitialBytes
	}
	for size < need {
		size *= 2
		if size > wasmCapabilityBufferBytes {
			size = wasmCapabilityBufferBytes
		}
	}
	*buf = make([]byte, size)
	return true
}
