package bridge

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
)

const (
	diffDumpMagic       = "JJCDIFF1"
	diffDumpFrameEntry  = 0x01
	diffDumpFrameEnd    = 0x00
	diffFlagIsSymlink   = 1 << 0
	diffFlagHasLeftData = 1 << 1
	diffFlagHasRightDat = 1 << 2
	maxDiffPathBytes    = 64 << 10
	maxDiffDataBytes    = 256 << 20
)

// DiffEntry captures one relative path's metadata, symlink targets, and raw content
// from a jj diff-tool left/right directory pair.
type DiffEntry struct {
	Path      string
	LeftMode  os.FileMode
	RightMode os.FileMode
	LeftLink  string
	RightLink string
	LeftData  []byte
	RightData []byte
	IsSymlink bool
}

type sideSnapshot struct {
	mode      os.FileMode
	link      string
	data      []byte
	isSymlink bool
}

// RunDiffDump walks leftDir and rightDir without dereferencing symlinks (omitting
// root JJ-INSTRUCTIONS) and writes framed diff entries to w.
func RunDiffDump(leftDir, rightDir string, w io.Writer) error {
	if w == nil {
		return errors.New("bridge: nil diff-dump writer")
	}
	absLeft, err := filepath.Abs(leftDir)
	if err != nil {
		return fmt.Errorf("bridge: resolve left dir %q: %w", leftDir, err)
	}
	absRight, err := filepath.Abs(rightDir)
	if err != nil {
		return fmt.Errorf("bridge: resolve right dir %q: %w", rightDir, err)
	}

	leftInfo, err := os.Stat(absLeft)
	if err != nil {
		return fmt.Errorf("bridge: stat left dir %q: %w", absLeft, err)
	}
	if !leftInfo.IsDir() {
		return fmt.Errorf("bridge: left path %q is not a directory", absLeft)
	}

	rightInfo, err := os.Stat(absRight)
	if err != nil {
		return fmt.Errorf("bridge: stat right dir %q: %w", absRight, err)
	}
	if !rightInfo.IsDir() {
		return fmt.Errorf("bridge: right path %q is not a directory", absRight)
	}

	leftMap := make(map[string]sideSnapshot)
	if err := walkDiffDir(absLeft, "", leftMap); err != nil {
		return fmt.Errorf("bridge: walk left dir %q: %w", absLeft, err)
	}

	rightMap := make(map[string]sideSnapshot)
	if err := walkDiffDir(absRight, "", rightMap); err != nil {
		return fmt.Errorf("bridge: walk right dir %q: %w", absRight, err)
	}

	paths := make([]string, 0, len(leftMap)+len(rightMap))
	for p := range leftMap {
		paths = append(paths, p)
	}
	for p := range rightMap {
		if _, ok := leftMap[p]; !ok {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)

	bw := bufio.NewWriter(w)
	if _, err := bw.WriteString(diffDumpMagic); err != nil {
		return err
	}
	for _, p := range paths {
		l, hasLeft := leftMap[p]
		r, hasRight := rightMap[p]
		entry := DiffEntry{
			Path:      p,
			IsSymlink: (hasLeft && l.isSymlink) || (hasRight && r.isSymlink),
		}
		if hasLeft {
			entry.LeftMode = l.mode
			entry.LeftLink = l.link
			entry.LeftData = l.data
		}
		if hasRight {
			entry.RightMode = r.mode
			entry.RightLink = r.link
			entry.RightData = r.data
		}
		if err := writeDiffEntry(bw, entry); err != nil {
			return err
		}
	}
	if err := bw.WriteByte(diffDumpFrameEnd); err != nil {
		return err
	}
	return bw.Flush()
}

func walkDiffDir(rootDir, relDir string, dst map[string]sideSnapshot) error {
	diskDir := rootDir
	if relDir != "" {
		diskDir = filepath.Join(rootDir, filepath.FromSlash(relDir))
	}
	dirEntries, err := os.ReadDir(diskDir)
	if err != nil {
		return err
	}
	for _, de := range dirEntries {
		name := de.Name()
		if relDir == "" && name == "JJ-INSTRUCTIONS" {
			continue
		}
		rel := name
		if relDir != "" {
			rel = path.Join(relDir, name)
		}
		fullPath := filepath.Join(diskDir, name)
		info, err := os.Lstat(fullPath)
		if err != nil {
			return err
		}

		mode := info.Mode()
		if mode&os.ModeSymlink != 0 {
			target, err := os.Readlink(fullPath)
			if err != nil {
				return err
			}
			dst[rel] = sideSnapshot{
				mode:      mode,
				link:      target,
				isSymlink: true,
			}
			continue
		}
		if info.IsDir() {
			if err := walkDiffDir(rootDir, rel, dst); err != nil {
				return err
			}
			continue
		}
		if mode.IsRegular() {
			data, err := os.ReadFile(fullPath)
			if err != nil {
				return err
			}
			if data == nil {
				data = []byte{}
			}
			dst[rel] = sideSnapshot{
				mode: mode,
				data: data,
			}
		}
	}
	return nil
}

func writeDiffEntry(bw *bufio.Writer, e DiffEntry) error {
	if err := bw.WriteByte(diffDumpFrameEntry); err != nil {
		return err
	}
	if err := writeLenBytes(bw, []byte(e.Path), maxDiffPathBytes); err != nil {
		return err
	}
	if err := binary.Write(bw, binary.BigEndian, uint32(e.LeftMode)); err != nil {
		return err
	}
	if err := binary.Write(bw, binary.BigEndian, uint32(e.RightMode)); err != nil {
		return err
	}

	var flags uint8
	if e.IsSymlink {
		flags |= diffFlagIsSymlink
	}
	if e.LeftData != nil {
		flags |= diffFlagHasLeftData
	}
	if e.RightData != nil {
		flags |= diffFlagHasRightDat
	}
	if err := bw.WriteByte(flags); err != nil {
		return err
	}
	if err := writeLenBytes(bw, []byte(e.LeftLink), maxDiffPathBytes); err != nil {
		return err
	}
	if err := writeLenBytes(bw, []byte(e.RightLink), maxDiffPathBytes); err != nil {
		return err
	}
	if err := writeLenBytes(bw, e.LeftData, maxDiffDataBytes); err != nil {
		return err
	}
	return writeLenBytes(bw, e.RightData, maxDiffDataBytes)
}

func writeLenBytes(bw *bufio.Writer, data []byte, maxBytes int) error {
	if len(data) > maxBytes {
		return fmt.Errorf("bridge: diff-dump field length %d exceeds limit %d", len(data), maxBytes)
	}
	if err := binary.Write(bw, binary.BigEndian, uint32(len(data))); err != nil {
		return err
	}
	if len(data) > 0 {
		_, err := bw.Write(data)
		return err
	}
	return nil
}

// DecodeDiffDump parses a framed diff-dump stream produced by RunDiffDump.
// An empty 0-byte input decodes as nil, nil.
func DecodeDiffDump(r io.Reader) ([]DiffEntry, error) {
	if r == nil {
		return nil, nil
	}
	br := bufio.NewReader(r)

	var magic [len(diffDumpMagic)]byte
	_, err := io.ReadFull(br, magic[:])
	if errors.Is(err, io.EOF) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("bridge: read diff-dump header: %w", err)
	}
	if string(magic[:]) != diffDumpMagic {
		return nil, fmt.Errorf("bridge: invalid diff-dump magic %q", string(magic[:]))
	}

	var entries []DiffEntry
	for {
		tag, err := br.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil, fmt.Errorf("bridge: unexpected EOF before end marker: %w", io.ErrUnexpectedEOF)
			}
			return nil, fmt.Errorf("bridge: read diff-dump frame tag: %w", err)
		}
		switch tag {
		case diffDumpFrameEnd:
			return entries, nil
		case diffDumpFrameEntry:
			entry, err := readDiffEntry(br)
			if err != nil {
				return nil, err
			}
			entries = append(entries, entry)
		default:
			return nil, fmt.Errorf("bridge: unknown diff-dump frame tag 0x%02x", tag)
		}
	}
}

func readDiffEntry(br *bufio.Reader) (DiffEntry, error) {
	pathBytes, err := readLenBytes(br, maxDiffPathBytes)
	if err != nil {
		return DiffEntry{}, err
	}
	var leftModeRaw, rightModeRaw uint32
	if err := binary.Read(br, binary.BigEndian, &leftModeRaw); err != nil {
		return DiffEntry{}, err
	}
	if err := binary.Read(br, binary.BigEndian, &rightModeRaw); err != nil {
		return DiffEntry{}, err
	}
	flags, err := br.ReadByte()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return DiffEntry{}, io.ErrUnexpectedEOF
		}
		return DiffEntry{}, err
	}
	leftLinkBytes, err := readLenBytes(br, maxDiffPathBytes)
	if err != nil {
		return DiffEntry{}, err
	}
	rightLinkBytes, err := readLenBytes(br, maxDiffPathBytes)
	if err != nil {
		return DiffEntry{}, err
	}
	leftDataBytes, err := readLenBytes(br, maxDiffDataBytes)
	if err != nil {
		return DiffEntry{}, err
	}
	rightDataBytes, err := readLenBytes(br, maxDiffDataBytes)
	if err != nil {
		return DiffEntry{}, err
	}

	entry := DiffEntry{
		Path:      string(pathBytes),
		LeftMode:  os.FileMode(leftModeRaw),
		RightMode: os.FileMode(rightModeRaw),
		LeftLink:  string(leftLinkBytes),
		RightLink: string(rightLinkBytes),
		IsSymlink: flags&diffFlagIsSymlink != 0,
	}
	if flags&diffFlagHasLeftData != 0 {
		if leftDataBytes == nil {
			leftDataBytes = []byte{}
		}
		entry.LeftData = leftDataBytes
	}
	if flags&diffFlagHasRightDat != 0 {
		if rightDataBytes == nil {
			rightDataBytes = []byte{}
		}
		entry.RightData = rightDataBytes
	}
	return entry, nil
}

func readLenBytes(br *bufio.Reader, maxBytes int) ([]byte, error) {
	var rawLen uint32
	if err := binary.Read(br, binary.BigEndian, &rawLen); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, io.ErrUnexpectedEOF
		}
		return nil, err
	}
	if int64(rawLen) > int64(maxBytes) {
		return nil, fmt.Errorf("bridge: diff-dump field length %d exceeds limit %d", rawLen, maxBytes)
	}
	n := int(rawLen)
	if n == 0 {
		return nil, nil
	}

	// Read in bounded chunks so a corrupt length prefix on a short stream fails
	// with ErrUnexpectedEOF before allocating the full declared buffer.
	const chunkCap = 64 << 10
	out := make([]byte, 0, min(n, chunkCap))
	var scratch [4096]byte
	remaining := n
	for remaining > 0 {
		step := min(remaining, len(scratch))
		readN, err := io.ReadFull(br, scratch[:step])
		out = append(out, scratch[:readN]...)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil, io.ErrUnexpectedEOF
			}
			return nil, err
		}
		remaining -= readN
	}
	return out, nil
}
