package local_test

import (
	"bytes"
	"encoding/binary"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/nojyerac/aeneas/runner/local"
)

// frame builds one Docker multiplexed log frame: 8-byte header
// (stream type, 3 padding bytes, big-endian payload size) followed by payload.
func frame(streamType byte, payload string) []byte {
	header := make([]byte, 8)
	header[0] = streamType
	binary.BigEndian.PutUint32(header[4:], uint32(len(payload))) //nolint:gosec // test fixture payloads are tiny
	return append(header, []byte(payload)...)
}

var _ = Describe("demuxLogs", func() {
	It("strips frame headers from interleaved stdout and stderr chunks", func() {
		var stream bytes.Buffer
		stream.Write(frame(1, "out line 1\n"))
		stream.Write(frame(2, "err line 1\n"))
		stream.Write(frame(1, "out line 2\n"))

		out, err := local.DemuxLogs(&stream)
		Expect(err).NotTo(HaveOccurred())
		Expect(out).To(Equal("out line 1\nerr line 1\nout line 2\n"))
		Expect(out).NotTo(ContainSubstring("\x01"))
		Expect(out).NotTo(ContainSubstring("\x02"))
	})

	It("returns empty output for an empty stream", func() {
		out, err := local.DemuxLogs(strings.NewReader(""))
		Expect(err).NotTo(HaveOccurred())
		Expect(out).To(BeEmpty())
	})

})
