package app

import (
	"bytes"
	"compress/gzip"
	"io"
	"strings"
	"testing"
)

func TestDecompressMihomoAssetValidatesGzipAndOutput(t *testing.T) {
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	if _, err := writer.Write([]byte("mihomo-binary")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := decompressMihomoAsset(bytes.NewReader(compressed.Bytes()), &output); err != nil {
		t.Fatalf("valid gzip asset rejected: %v", err)
	}
	if output.String() != "mihomo-binary" {
		t.Fatalf("decompressed output = %q", output.String())
	}
	if err := decompressMihomoAsset(strings.NewReader("not gzip"), io.Discard); err == nil {
		t.Fatal("invalid gzip stream was accepted")
	}
}

func TestIsGzipHeader(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want bool
	}{
		{name: "gzip magic", data: []byte{0x1f, 0x8b, 0x08}, want: true},
		{name: "HTML proxy error page", data: []byte("<h"), want: false},
		{name: "short response", data: []byte{0x1f}, want: false},
		{name: "empty response", data: nil, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isGzipHeader(tt.data); got != tt.want {
				t.Fatalf("isGzipHeader() = %v, want %v", got, tt.want)
			}
		})
	}
}


func TestDecompressMihomoAssetEnforcesOutputLimitAndChecksum(t *testing.T) {
	makeGzip := func(data []byte) []byte {
		var compressed bytes.Buffer
		writer := gzip.NewWriter(&compressed)
		if _, err := writer.Write(data); err != nil { t.Fatal(err) }
		if err := writer.Close(); err != nil { t.Fatal(err) }
		return compressed.Bytes()
	}
	var limited bytes.Buffer
	if err := decompressMihomoAssetWithLimit(bytes.NewReader(makeGzip([]byte("12345"))), &limited, 4); err == nil {
		t.Fatal("decompressed output exceeding the configured limit was accepted")
	}
	valid := makeGzip([]byte("checksum"))
	valid[len(valid)-8] ^= 0xff
	if err := decompressMihomoAsset(bytes.NewReader(valid), io.Discard); err == nil {
		t.Fatal("gzip checksum mismatch was accepted")
	}
}
