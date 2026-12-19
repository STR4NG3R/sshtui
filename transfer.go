package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pkg/sftp"
)

// fsys is the small part of a file system the copy needs, implemented for
// SFTP (a pane) and for the local disk (the clipboard).
type fsys interface {
	Lstat(p string) (os.FileInfo, error)
	ReadDir(p string) ([]os.FileInfo, error)
	Open(p string) (io.ReadCloser, error)
	CreateExcl(p string) (io.WriteCloser, error)
	Mkdir(p string) error
	Chmod(p string, m os.FileMode) error
	RemoveAll(p string) error
	Join(a ...string) string
	Base(p string) string
}

type remoteFS struct{ c *sftp.Client }

func (r remoteFS) Lstat(p string) (os.FileInfo, error)     { return r.c.Lstat(p) }
func (r remoteFS) ReadDir(p string) ([]os.FileInfo, error) { return r.c.ReadDir(p) }
func (r remoteFS) Open(p string) (io.ReadCloser, error)    { return r.c.Open(p) }
func (r remoteFS) CreateExcl(p string) (io.WriteCloser, error) {
	return r.c.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
}
func (r remoteFS) Mkdir(p string) error                { return r.c.Mkdir(p) }
func (r remoteFS) Chmod(p string, m os.FileMode) error { return r.c.Chmod(p, m) }
func (r remoteFS) RemoveAll(p string) error            { return r.c.RemoveAll(p) }
func (r remoteFS) Join(a ...string) string             { return path.Join(a...) }
func (r remoteFS) Base(p string) string                { return path.Base(p) }

// localFS writes private copies: files 0600, folders 0700, no chmod.
type localFS struct{}

func (localFS) Lstat(p string) (os.FileInfo, error) { return os.Lstat(p) }
func (localFS) ReadDir(p string) ([]os.FileInfo, error) {
	ents, err := os.ReadDir(p)
	var out []os.FileInfo
	for _, e := range ents {
		if fi, err := e.Info(); err == nil {
			out = append(out, fi)
		}
	}
	return out, err
}
func (localFS) Open(p string) (io.ReadCloser, error) { return os.Open(p) }
func (localFS) CreateExcl(p string) (io.WriteCloser, error) {
	return os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
}
func (localFS) Mkdir(p string) error            { return os.Mkdir(p, 0o700) }
func (localFS) Chmod(string, os.FileMode) error { return nil }
func (localFS) RemoveAll(p string) error        { return os.RemoveAll(p) }
func (localFS) Join(a ...string) string         { return filepath.Join(a...) }
func (localFS) Base(p string) string            { return filepath.Base(p) }

// treeSize counts the regular files and bytes under p. Symlinks and special
// files are skipped (following links could loop or leave the folder).
func treeSize(fs fsys, p string) (files int, bytes int64, err error) {
	fi, err := fs.Lstat(p)
	if err != nil {
		return 0, 0, err
	}
	switch {
	case fi.Mode().IsRegular():
		return 1, fi.Size(), nil
	case !fi.IsDir():
		return 0, 0, nil
	}
	ents, err := fs.ReadDir(p)
	if err != nil {
		return 0, 0, err
	}
	for _, e := range ents {
		f, b, err := treeSize(fs, fs.Join(p, e.Name()))
		if err != nil {
			return files, bytes, err
		}
		files, bytes = files+f, bytes+b
	}
	return files, bytes, nil
}

// uniqueName returns name, or "name (N).ext" (files) / "name (N)" (folders).
func uniqueName(name string, i int, dir bool) string {
	if i == 0 {
		return name
	}
	ext := ""
	if !dir {
		ext = path.Ext(name)
	}
	return fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), i, ext)
}

// progress reports bytes copied in the status bar while a copy runs.
type progress struct {
	name  string
	total int64
	done  atomic.Int64
	stop  chan struct{}
}

func startProgress(name string, total int64) *progress {
	pr := &progress{name: name, total: total, stop: make(chan struct{})}
	go func() {
		t := time.NewTicker(300 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-pr.stop:
				return
			case <-t.C:
				send(statusMsg(T("file.progress", pr.name, humanSize(pr.done.Load()), humanSize(pr.total))))
			}
		}
	}()
	return pr
}

func (pr *progress) end() { close(pr.stop) }

// copyTree copies the file or folder src into the folder dstDir, under a
// name that does not exist yet. Nothing existing is ever replaced. On
// failure the partial copy (which this function created) is removed.
func copyTree(src fsys, srcPath string, dst fsys, dstDir string, pr *progress) (string, error) {
	fi, err := src.Lstat(srcPath)
	if err != nil {
		return "", srcErr{err}
	}
	if !fi.IsDir() && !fi.Mode().IsRegular() {
		return "", errors.New(T("file.special"))
	}
	name := src.Base(srcPath)
	for i := 0; i < 1000; i++ {
		target := dst.Join(dstDir, uniqueName(name, i, fi.IsDir()))
		if fi.IsDir() {
			err = dst.Mkdir(target)
			if err == nil {
				err = copyDirInto(src, srcPath, dst, target, pr)
				if err == nil {
					_ = dst.Chmod(target, fi.Mode().Perm()|0o700)
				}
			}
		} else {
			var out io.WriteCloser
			out, err = dst.CreateExcl(target)
			if err == nil {
				err = copyFileTo(src, srcPath, out, pr)
				if err == nil {
					_ = dst.Chmod(target, fi.Mode().Perm())
				}
			}
		}
		if err == nil {
			return target, nil
		}
		if _, serr := dst.Lstat(target); serr != nil {
			return "", err // nothing was created: permissions, etc.
		}
		if errors.Is(err, errCopy) {
			_ = dst.RemoveAll(target)
			return "", err
		}
		// the name was taken: try the next one
	}
	return "", errors.New(T("file.toomany"))
}

// errCopy marks failures after the target was created.
var errCopy = errors.New("copy failed")

type copyErr struct{ err error }

func (e copyErr) Error() string        { return e.err.Error() }
func (e copyErr) Is(target error) bool { return target == errCopy }
func (e copyErr) Unwrap() error        { return e.err }

func copyFileTo(src fsys, p string, out io.WriteCloser, pr *progress) error {
	in, err := src.Open(p)
	if err != nil {
		out.Close()
		return copyErr{srcErr{err}}
	}
	defer in.Close()
	_, err = io.Copy(out, io.TeeReader(in, countWriter{&pr.done}))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return copyErr{err}
	}
	return nil
}

// copyDirInto copies the contents of folder src into the new folder dst.
func copyDirInto(src fsys, srcDir string, dst fsys, dstDir string, pr *progress) error {
	ents, err := src.ReadDir(srcDir)
	if err != nil {
		return copyErr{srcErr{err}}
	}
	for _, e := range ents {
		s, d := src.Join(srcDir, e.Name()), dst.Join(dstDir, e.Name())
		switch {
		case e.IsDir():
			if err := dst.Mkdir(d); err != nil {
				return copyErr{err}
			}
			if err := copyDirInto(src, s, dst, d, pr); err != nil {
				return err
			}
			_ = dst.Chmod(d, e.Mode().Perm()|0o700)
		case e.Mode().IsRegular():
			out, err := dst.CreateExcl(d)
			if err != nil {
				return copyErr{err}
			}
			if err := copyFileTo(src, s, out, pr); err != nil {
				return err
			}
			_ = dst.Chmod(d, e.Mode().Perm())
		}
	}
	return nil
}

type countWriter struct{ n *atomic.Int64 }

func (c countWriter) Write(b []byte) (int, error) { c.n.Add(int64(len(b))); return len(b), nil }
