package bpmpkg

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"fmt"
	"io"
	"os"
	"time"
)

// BuildDeb creates a minimal but valid .deb package deterministically.
func BuildDeb(opts *Options) (string, error) {
	entries, err := FSWalk(opts.Chdir, opts.Prefix, true)
	if err != nil {
		return "", err
	}

	var dataBuf bytes.Buffer
	dataGz := gzip.NewWriter(&dataBuf)
	dataGz.ModTime = time.Unix(0, 0)
	tw := tar.NewWriter(dataGz)
	md5list := new(bytes.Buffer)

	for _, e := range entries {
		hdr := &tar.Header{
			Name:    e.Rel,
			Mode:    int64(e.Mode),
			Size:    e.Size,
			ModTime: time.Unix(0, 0),
			Uid:     0,
			Gid:     0,
			Uname:   "root",
			Gname:   "root",
		}

		switch e.Type {
		case NodeDir:
			hdr.Typeflag = tar.TypeDir
		case NodeSymlink:
			hdr.Typeflag = tar.TypeSymlink
			hdr.Linkname = e.Linkname
		case NodeFile:
			hdr.Typeflag = tar.TypeReg
		}

		if err := tw.WriteHeader(hdr); err != nil {
			return "", err
		}

		if e.Type == NodeFile {
			f, err := os.Open(e.Abs)
			if err != nil {
				return "", err
			}
			defer f.Close()

			h := md5.New()
			if _, err := io.Copy(io.MultiWriter(tw, h), f); err != nil {
				return "", err
			}
			fmt.Fprintf(md5list, "%x  %s\n", h.Sum(nil), e.Rel)
		}
	}

	tw.Close()
	dataGz.Close()

	// Build control.tar.gz
	var ctrlBuf bytes.Buffer
	ctrlGz := gzip.NewWriter(&ctrlBuf)
	ctrlGz.ModTime = time.Unix(0, 0)
	cw := tar.NewWriter(ctrlGz)

	control := fmt.Sprintf(`Package: %s
Version: %s
Architecture: %s
Maintainer: %s
Description: %s
`, opts.Name, opts.Version, opts.Arch, opts.Maintainer, opts.Description)

	writeCtrl := func(name string, body []byte) {
		h := &tar.Header{
			Name:    name,
			Mode:    0644,
			Size:    int64(len(body)),
			ModTime: time.Unix(0, 0),
		}
		cw.WriteHeader(h)
		cw.Write(body)
	}
	writeCtrl("control", []byte(control))
	writeCtrl("md5sums", md5list.Bytes())
	cw.Close()
	ctrlGz.Close()

	// Assemble .deb ar archive
	out := fmt.Sprintf("%s_%s_%s.deb", opts.Name, opts.Version, opts.Arch)
	f, err := os.Create(out)
	if err != nil {
		return "", err
	}
	defer f.Close()

	f.Write([]byte("!<arch>\n"))
	if err := writeArMember(f, "debian-binary", []byte("2.0\n")); err != nil {
		return "", err
	}
	if err := writeArMember(f, "control.tar.gz", ctrlBuf.Bytes()); err != nil {
		return "", err
	}
	if err := writeArMember(f, "data.tar.gz", dataBuf.Bytes()); err != nil {
		return "", err
	}

	fmt.Printf("✅ built %s\n", out)
	return out, nil
}

// writeArMember writes an ar(5) member with deterministic headers.
func writeArMember(w io.Writer, name string, data []byte) error {
	header := fmt.Sprintf("%-16s%-12d%-6d%-6d%-8o%-10d`\n",
		name, 0, 0, 0, 0644, len(data))
	if len(header) != 60 {
		return fmt.Errorf("invalid ar header length for %s", name)
	}
	if _, err := io.WriteString(w, header); err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	if len(data)%2 != 0 {
		_, err := w.Write([]byte{'\n'})
		return err
	}
	return nil
}
