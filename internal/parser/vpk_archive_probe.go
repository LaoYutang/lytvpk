package parser

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"io"
	"os"
)

// ArchiveFormatError adds a confirmed compression format to a VPK magic error.
type ArchiveFormatError struct {
	Format string
	cause  error
}

func (err *ArchiveFormatError) Error() string { return err.cause.Error() }
func (err *ArchiveFormatError) Unwrap() error { return err.cause }

// probeArchiveFormat reads format records only. It does not open archive entries.
func probeArchiveFormat(file *os.File) string {
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	var header [32]byte
	n, err := file.ReadAt(header[:], 0)
	if n < 12 || (err != nil && err != io.EOF) {
		return ""
	}
	prefix := header[:n]
	size := info.Size()
	switch string(prefix[:4]) {
	case "PK\x03\x04", "PK\x05\x06":
		if hasZIPDirectory(file, size, prefix) {
			return "ZIP"
		}
	case "7z\xbc\xaf":
		if has7zHeaders(file, size, prefix) {
			return "7z"
		}
	case "Rar!":
		if hasRARHeader(file, size, prefix) {
			return "RAR"
		}
	}
	return ""
}

// hasZIPDirectory confirms the end record and a central directory header with
// fixed reads, without indexing an unbounded number of files.
func hasZIPDirectory(r io.ReaderAt, size int64, prefix []byte) bool {
	const endSize = 22
	tail := make([]byte, min(size, endSize+65535)) // End record plus maximum comment.
	tailOffset := size - int64(len(tail))
	if _, err := r.ReadAt(tail, tailOffset); err != nil {
		return false
	}
	for index := len(tail) - endSize; index >= 0; index-- {
		end := tail[index:]
		if string(end[:4]) != "PK\x05\x06" || int(binary.LittleEndian.Uint16(end[20:])) != len(end)-endSize {
			continue
		}
		if binary.LittleEndian.Uint32(end[4:]) != 0 {
			return false // This file must contain the start and end records.
		}
		recordsHere := uint64(binary.LittleEndian.Uint16(end[8:]))
		records := uint64(binary.LittleEndian.Uint16(end[10:]))
		dirSize := uint64(binary.LittleEndian.Uint32(end[12:]))
		dirOffset := uint64(binary.LittleEndian.Uint32(end[16:]))
		dirEnd := uint64(tailOffset + int64(index))
		if records == 0xffff || dirSize == 0xffffffff || dirOffset == 0xffffffff {
			var zip64 [56]byte
			if !readZIP64End(r, dirEnd, zip64[:]) {
				return false
			}
			recordsHere = binary.LittleEndian.Uint64(zip64[24:])
			records = binary.LittleEndian.Uint64(zip64[32:])
			dirSize = binary.LittleEndian.Uint64(zip64[40:])
			dirOffset = binary.LittleEndian.Uint64(zip64[48:])
			dirEnd -= 20 + 12 + binary.LittleEndian.Uint64(zip64[4:])
		}
		if recordsHere != records || dirOffset > dirEnd || dirSize != dirEnd-dirOffset {
			return false
		}
		if records == 0 {
			return dirOffset == 0 && dirSize == 0 && string(prefix[:4]) == "PK\x05\x06"
		}
		if len(prefix) < 30 || string(prefix[:4]) != "PK\x03\x04" || dirSize/46 < records {
			return false
		}
		localSize := uint64(30) + uint64(binary.LittleEndian.Uint16(prefix[26:])) + uint64(binary.LittleEndian.Uint16(prefix[28:]))
		var central [46]byte
		if localSize > dirOffset {
			return false
		}
		if _, err := r.ReadAt(central[:], int64(dirOffset)); err != nil || string(central[:4]) != "PK\x01\x02" {
			return false
		}
		centralSize := uint64(46) + uint64(binary.LittleEndian.Uint16(central[28:])) +
			uint64(binary.LittleEndian.Uint16(central[30:])) + uint64(binary.LittleEndian.Uint16(central[32:]))
		return centralSize <= dirSize
	}
	return false
}

func readZIP64End(r io.ReaderAt, endOffset uint64, end []byte) bool {
	var locator [20]byte
	if endOffset < uint64(len(locator))+uint64(len(end)) {
		return false
	}
	locatorOffset := endOffset - uint64(len(locator))
	if _, err := r.ReadAt(locator[:], int64(locatorOffset)); err != nil || string(locator[:4]) != "PK\x06\x07" {
		return false
	}
	if binary.LittleEndian.Uint32(locator[4:]) != 0 || binary.LittleEndian.Uint32(locator[16:]) != 1 {
		return false
	}
	offset := binary.LittleEndian.Uint64(locator[8:])
	if offset > locatorOffset-uint64(len(end)) {
		return false
	}
	if _, err := r.ReadAt(end, int64(offset)); err != nil || string(end[:4]) != "PK\x06\x06" {
		return false
	}
	return binary.LittleEndian.Uint64(end[4:]) == locatorOffset-offset-12 && binary.LittleEndian.Uint64(end[16:]) == 0
}

func has7zHeaders(r io.ReaderAt, size int64, header []byte) bool {
	const headerSize = 32
	if size < headerSize || len(header) != headerSize || !bytes.HasPrefix(header, []byte("7z\xbc\xaf\x27\x1c\x00")) {
		return false
	}
	if crc32.ChecksumIEEE(header[12:]) != binary.LittleEndian.Uint32(header[8:]) {
		return false
	}
	offset := binary.LittleEndian.Uint64(header[12:])
	length := binary.LittleEndian.Uint64(header[20:])
	wantCRC := binary.LittleEndian.Uint32(header[28:])
	available := uint64(size - headerSize)
	if offset > available || length > available-offset || length > 4<<20 {
		return false
	}
	if length == 0 {
		return available == 0 && offset == 0 && wantCRC == 0
	}
	if length < 2 {
		return false
	}
	nextOffset := int64(offset) + headerSize
	var id [1]byte
	if _, err := r.ReadAt(id[:], nextOffset); err != nil || (id[0] != 0x01 && id[0] != 0x17) {
		return false
	}
	checksum, ok := archiveHeaderChecksum(r, nextOffset, int64(length))
	return ok && checksum == wantCRC
}

func hasRARHeader(r io.ReaderAt, size int64, header []byte) bool {
	switch {
	case bytes.HasPrefix(header, []byte("Rar!\x1a\x07\x00")):
		const markerSize, minimumHeaderSize = 7, 13
		if len(header) < markerSize+minimumHeaderSize || header[9] != 0x73 {
			return false
		}
		length := int64(binary.LittleEndian.Uint16(header[12:]))
		if length < minimumHeaderSize || length > size-markerSize {
			return false
		}
		if binary.LittleEndian.Uint16(header[10:])&0x0002 != 0 {
			length = minimumHeaderSize // Legacy RAR comments are outside the main header CRC.
		}
		checksum, ok := archiveHeaderChecksum(r, markerSize+2, length-2)
		return ok && uint16(checksum) == binary.LittleEndian.Uint16(header[7:])
	case bytes.HasPrefix(header, []byte("Rar!\x1a\x07\x01\x00")):
		const sizeOffset = 12 // Eight-byte signature and four-byte header CRC.
		length, lengthBytes := binary.Uvarint(header[sizeOffset:])
		if lengthBytes <= 0 || length < 3 || length > 2<<20 {
			return false
		}
		kind, kindBytes := binary.Uvarint(header[sizeOffset+lengthBytes:])
		if kindBytes <= 0 || (kind != 1 && (kind != 4 || length < 21)) {
			return false
		}
		headerLength := int64(length) + int64(lengthBytes)
		if headerLength > size-sizeOffset {
			return false
		}
		checksum, ok := archiveHeaderChecksum(r, sizeOffset, headerLength)
		return ok && checksum == binary.LittleEndian.Uint32(header[8:])
	}
	return false
}

func archiveHeaderChecksum(r io.ReaderAt, offset, length int64) (uint32, bool) {
	checksum := crc32.NewIEEE()
	_, err := io.CopyN(checksum, io.NewSectionReader(r, offset, length), length)
	return checksum.Sum32(), err == nil
}
