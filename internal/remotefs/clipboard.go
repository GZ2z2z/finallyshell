package remotefs

import (
	"context"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/pkg/sftp"
)

// StageClipboardFiles downloads a selection into a private, empty directory.
// It creates empty subdirectories and refuses to overwrite local names.
func StageClipboardFiles(ctx context.Context, c *sftp.Client, srcs []string, dir string, measured func(int64), progress Progress) ([]string, error) {
	var total int64
	for _, src := range srcs {
		size, err := remoteSize(ctx, c, src)
		if err != nil {
			return nil, err
		}
		total += size
	}
	measured(total)
	var done int64
	cnt := &counter{ctx: ctx, done: &done, progress: progress}
	paths := make([]string, 0, len(srcs))
	for _, src := range srcs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dst, err := stageClipboardPath(dir, path.Base(src))
		if err != nil {
			return nil, err
		}
		fi, err := c.Stat(src)
		if err != nil {
			return nil, err
		}
		switch {
		case fi.Mode().IsRegular():
			err = downloadFile(c, src, dst, fi, cnt, os.O_EXCL)
		case fi.IsDir():
			err = stageClipboardDir(c, src, dst, cnt)
		default:
			err = &UnsupportedFileError{Path: src}
		}
		if err != nil {
			return nil, err
		}
		paths = append(paths, dst)
	}
	return paths, ctx.Err()
}

func stageClipboardDir(c *sftp.Client, src, dst string, cnt *counter) error {
	if err := os.Mkdir(dst, 0o755); err != nil {
		return err
	}
	return walkRemote(cnt.ctx, c, src, func(p string, fi fs.FileInfo) error {
		rel, ok := strings.CutPrefix(p, src+"/")
		if !ok {
			return &UnsafeEntryError{p}
		}
		target, err := stageClipboardPath(dst, rel)
		if err != nil {
			return err
		}
		if fi.IsDir() {
			return os.Mkdir(target, 0o755)
		}
		return downloadFile(c, p, target, fi, cnt, os.O_EXCL)
	})
}

func stageClipboardPath(dir, rel string) (string, error) {
	local := filepath.FromSlash(rel)
	if !filepath.IsLocal(local) || rel == "." {
		return "", &UnsafeEntryError{rel}
	}
	if windowsNames {
		for _, part := range strings.Split(rel, "/") {
			if !WindowsNameOK(part) {
				return "", &WindowsNameError{rel}
			}
		}
	}
	return filepath.Join(dir, local), nil
}

// UnsupportedFileError describes a selection that is neither a file nor a folder.
type UnsupportedFileError struct{ Path string }

func (e *UnsupportedFileError) Error() string { return "unsupported remote file: " + e.Path }
