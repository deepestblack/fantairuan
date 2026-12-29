package spider

import "testing"

func TestEnsureCapabilityBufferGrowsOnDemand(t *testing.T) {
	var buf []byte
	if !ensureCapabilityBuffer(&buf, 1) {
		t.Fatal("initial allocation rejected")
	}
	if len(buf) != wasmCapabilityInitialBytes {
		t.Fatalf("initial buffer = %d, want %d", len(buf), wasmCapabilityInitialBytes)
	}
	// 典型 HTML 能力响应（数百 KiB）必须装进起始缓冲，不走扩容拷贝。
	if !ensureCapabilityBuffer(&buf, 512<<10) || len(buf) != wasmCapabilityInitialBytes {
		t.Fatalf("typical response grew buffer to %d, want initial %d", len(buf), wasmCapabilityInitialBytes)
	}
	if !ensureCapabilityBuffer(&buf, 1536<<10) {
		t.Fatal("grow rejected")
	}
	if len(buf) != 2<<20 {
		t.Fatalf("grown buffer = %d, want %d", len(buf), 2<<20)
	}
	if !ensureCapabilityBuffer(&buf, 128<<10) {
		t.Fatal("shrink-plan should be a no-op")
	}
	if len(buf) != 2<<20 {
		t.Fatalf("buffer changed on no-op: %d", len(buf))
	}
}

func TestEnsureCapabilityBufferRejectsAboveLimit(t *testing.T) {
	buf := make([]byte, wasmCapabilityInitialBytes)
	if ensureCapabilityBuffer(&buf, wasmCapabilityBufferBytes+1) {
		t.Fatal("buffer above limit was accepted")
	}
	if len(buf) != wasmCapabilityInitialBytes {
		t.Fatalf("rejected grow changed buffer length to %d", len(buf))
	}
}
