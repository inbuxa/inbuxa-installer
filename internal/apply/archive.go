// SPDX-FileCopyrightText: 2026 Coffey Labs LLC
// SPDX-License-Identifier: AGPL-3.0-or-later

package apply

// Archives of the server's data are written here rather than by tar -z.
// gzip runs on one core, and while it does the server is stopped: a store of
// a few hundred gigabytes meant hours of downtime for a backup, an upgrade
// or a move (#148). tar now only reads the files, and the installer
// compresses on every core.
//
// The file is still a .tar.gz that tar -xzf, gzip -d and every other gzip
// reader take: it is a run of gzip members, one per block, and a gzip file
// may hold any number of members, read back as one stream (RFC 1952, 2.2).

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// gzipBlock is how much each core compresses at a time. Each block costs a
// member header and starts its dictionary afresh; at 4 MiB neither shows in
// the archive's size.
const gzipBlock = 4 << 20

// tarGz runs tar, which writes an uncompressed archive to its standard
// output, and writes it to name gzipped. name must not exist yet; it is made
// readable by root alone, and removed again if anything fails.
func tarGz(ctx context.Context, name string, tar *exec.Cmd) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	fail := func(err error) error {
		f.Close()
		os.Remove(name)
		return err
	}
	out, err := tar.StdoutPipe()
	if err != nil {
		return fail(err)
	}
	var stderr strings.Builder
	tar.Stderr = &stderr
	if err := tar.Start(); err != nil {
		return fail(err)
	}
	zerr := parallelGzip(ctx, f, out, runtime.NumCPU())
	if zerr != nil {
		// tar may be blocked writing to a pipe no one reads any more.
		tar.Process.Kill()
	}
	terr := tar.Wait()
	switch {
	case zerr != nil:
		return fail(fmt.Errorf("compressing the archive: %w", zerr))
	case terr != nil:
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fail(fmt.Errorf("%s: %w: %s", strings.Join(tar.Args, " "), terr, msg))
		}
		return fail(fmt.Errorf("%s: %w", strings.Join(tar.Args, " "), terr))
	}
	if err := f.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// parallelGzip copies src to dst as gzip, compressing up to workers blocks
// at once and writing them in order.
func parallelGzip(ctx context.Context, dst io.Writer, src io.Reader, workers int) error {
	if workers < 1 {
		workers = 1
	}
	type result struct {
		b   []byte
		err error
	}
	// order holds each block's result, in the order the blocks were read;
	// its size bounds how far reading runs ahead of writing.
	order := make(chan chan result, workers)
	stop := make(chan struct{})
	slots := make(chan struct{}, workers)
	var readErr error
	go func() {
		defer close(order)
		for {
			buf := make([]byte, gzipBlock)
			n, err := io.ReadFull(src, buf)
			if n > 0 {
				ch := make(chan result, 1)
				select {
				case order <- ch:
				case <-stop:
					return
				}
				slots <- struct{}{}
				go func(b []byte) {
					defer func() { <-slots }()
					var out bytes.Buffer
					zw := gzip.NewWriter(&out)
					_, err := zw.Write(b)
					if cerr := zw.Close(); err == nil {
						err = cerr
					}
					ch <- result{out.Bytes(), err}
				}(buf[:n])
			}
			switch {
			case err == io.EOF || err == io.ErrUnexpectedEOF:
				return
			case err != nil:
				readErr = err
				return
			}
		}
	}()
	var werr error
	wrote := false
	for ch := range order {
		r := <-ch
		if werr != nil {
			continue
		}
		switch {
		case r.err != nil:
			werr = r.err
		case ctx.Err() != nil:
			werr = ctx.Err()
		default:
			_, werr = dst.Write(r.b)
			wrote = true
		}
		if werr != nil {
			close(stop)
		}
	}
	if werr != nil {
		return werr
	}
	// The channel closed after readErr was set, so reading it is safe.
	if readErr != nil {
		return readErr
	}
	if !wrote {
		// Nothing to compress is still a gzip file, an empty one.
		zw := gzip.NewWriter(dst)
		return zw.Close()
	}
	return nil
}
