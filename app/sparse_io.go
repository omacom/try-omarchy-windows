package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
)

const (
	sparseChunkSize = 1 << 20  // 1 MiB pipeline buffer
	sparseBlockSize = 64 << 10 // 64 KiB NTFS sparse compression unit
	sparsePoolDepth = 6
)

var zeroSparseBlock [sparseBlockSize]byte

type sparseWriteChunk struct {
	buf []byte
	n   int
	off int64
}

// writeSparseCoalesced writes buf at baseOff while skipping all-zero 64 KiB
// blocks so NTFS keeps sparse holes at its native 64 KiB granularity.
// Contiguous non-zero blocks are coalesced into a single WriteAt call.
func writeSparseCoalesced(dst *os.File, buf []byte, baseOff int64) error {
	runStart := -1
	for i := 0; i < len(buf); i += sparseBlockSize {
		end := min(i+sparseBlockSize, len(buf))
		chunk := buf[i:end]
		if bytes.Equal(chunk, zeroSparseBlock[:len(chunk)]) {
			if runStart >= 0 {
				if _, err := dst.WriteAt(buf[runStart:i], baseOff+int64(runStart)); err != nil {
					return err
				}
				runStart = -1
			}
			continue
		}
		if runStart < 0 {
			runStart = i
		}
	}
	if runStart >= 0 {
		if _, err := dst.WriteAt(buf[runStart:], baseOff+int64(runStart)); err != nil {
			return err
		}
	}
	return nil
}

// sparseDecompressAndHash decodes src into dst sparsely while computing the
// uncompressed SHA-256 inline and overlapping decode/hash with disk writes.
func sparseDecompressAndHash(dst *os.File, src io.Reader, srcTotal int64, counted *countingReader, ui *progressUI) (string, error) {
	freeCh := make(chan []byte, sparsePoolDepth)
	for range sparsePoolDepth {
		freeCh <- make([]byte, sparseChunkSize)
	}
	writeCh := make(chan sparseWriteChunk, sparsePoolDepth)
	writerDone := make(chan error, 1)

	go func() {
		for item := range writeCh {
			if err := writeSparseCoalesced(dst, item.buf[:item.n], item.off); err != nil {
				writerDone <- err
				return
			}
			freeCh <- item.buf
		}
		writerDone <- nil
	}()

	hasher := sha256.New()
	var off int64
	var readErr error
	var writeErr error
	writerExited := false

	for {
		if err := checkSetupCancelled(); err != nil {
			readErr = err
			break
		}
		var buf []byte
		select {
		case buf = <-freeCh:
		case err := <-writerDone:
			writerExited = true
			writeErr = err
			break
		}
		if writerExited {
			break
		}
		n, err := io.ReadFull(src, buf)
		if n > 0 {
			_, _ = hasher.Write(buf[:n])
			select {
			case writeCh <- sparseWriteChunk{buf: buf, n: n, off: off}:
			case werr := <-writerDone:
				writerExited = true
				writeErr = werr
				break
			}
			if writerExited {
				break
			}
			off += int64(n)
			if ui != nil && counted != nil {
				ui.setProgress(counted.n.Load(), srcTotal)
			}
		} else {
			freeCh <- buf
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			break
		}
		if err != nil {
			readErr = err
			break
		}
	}

	close(writeCh)
	if !writerExited {
		writeErr = <-writerDone
	}
	if readErr != nil {
		return "", readErr
	}
	if writeErr != nil {
		return "", writeErr
	}
	if err := dst.Truncate(off); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

type sparseRange struct {
	offset int64
	length int64
}

// sparseCopyRanges copies only the specified byte ranges from src to dst using
// overlapped read/write I/O and 64 KiB coalesced zero-skipping.
func sparseCopyRanges(dst, src *os.File, total int64, ranges []sparseRange, ui *progressUI) error {
	freeCh := make(chan []byte, sparsePoolDepth)
	for range sparsePoolDepth {
		freeCh <- make([]byte, sparseChunkSize)
	}
	writeCh := make(chan sparseWriteChunk, sparsePoolDepth)
	writerDone := make(chan error, 1)

	go func() {
		for item := range writeCh {
			if err := writeSparseCoalesced(dst, item.buf[:item.n], item.off); err != nil {
				writerDone <- err
				return
			}
			if ui != nil {
				ui.setProgress(item.off+int64(item.n), total)
			}
			freeCh <- item.buf
		}
		writerDone <- nil
	}()

	var readErr error
	var writeErr error
	writerExited := false

rangesLoop:
	for _, r := range ranges {
		pos := r.offset
		end := min(r.offset+r.length, total)
		for pos < end {
			if err := checkSetupCancelled(); err != nil {
				readErr = err
				break rangesLoop
			}
			var buf []byte
			select {
			case buf = <-freeCh:
			case err := <-writerDone:
				writerExited = true
				writeErr = err
				break rangesLoop
			}
			want := int(min(int64(len(buf)), end-pos))
			n, err := src.ReadAt(buf[:want], pos)
			if n > 0 {
				select {
				case writeCh <- sparseWriteChunk{buf: buf, n: n, off: pos}:
				case werr := <-writerDone:
					writerExited = true
					writeErr = werr
					break rangesLoop
				}
				pos += int64(n)
			} else {
				freeCh <- buf
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				readErr = fmt.Errorf("reading %s: %w", src.Name(), err)
				break rangesLoop
			}
		}
	}

	close(writeCh)
	if !writerExited {
		writeErr = <-writerDone
	}
	if readErr != nil {
		return readErr
	}
	if writeErr != nil {
		return writeErr
	}
	if ui != nil {
		ui.setProgress(total, total)
	}
	return dst.Truncate(total)
}
