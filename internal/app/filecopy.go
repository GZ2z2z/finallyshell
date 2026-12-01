package app

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"finallyshell/internal/remotefs"
	"finallyshell/locales"

	"github.com/egoist/mygo/transfer"
)

const gnomeCopiedFiles transfer.Format = "x-special/gnome-copied-files"

func (a *App) copyRemoteFiles(s *Session, names []string) {
	if s.sftp == nil || s.files.cwd == "" || len(names) == 0 {
		return
	}
	srcs := make([]string, len(names))
	for i, name := range names {
		if path.Base(name) != name || filepath.Base(name) != name || !filepath.IsLocal(name) || name == "." {
			a.notify(locales.BadFileName())
			return
		}
		srcs[i] = path.Join(s.files.cwd, name)
	}
	a.enqueue(&transferJob{
		sess: s, sftp: s.sftp, dir: download, src: srcs[0], srcs: srcs,
		copyID: a.transfers.nextClipboardCopy(),
	})
}

func (q *transferQueue) nextClipboardCopy() uint64 {
	q.clipboardID++
	return q.clipboardID
}

func (q *transferQueue) newClipboardDir() (string, error) {
	if q.clipboardRoot == "" {
		root, err := os.MkdirTemp("", "finallyshell-clipboard-")
		if err != nil {
			return "", err
		}
		q.clipboardRoot = root
	}
	return os.MkdirTemp(q.clipboardRoot, "")
}

func (a *App) stageClipboardCopy(ctx context.Context, t *transferJob, report remotefs.ArchiveProgress) ([]string, error) {
	return remotefs.StageClipboardFiles(ctx, t.sftp, t.srcs, t.copyDir, func(total int64) {
		a.post(func() {
			t.total = total
			a.showTransfers()
		})
	}, func(done int64) {
		report(done, "")
	})
}

type clipboardWriteError struct{ err error }

func (e clipboardWriteError) Error() string { return e.err.Error() }
func (e clipboardWriteError) Unwrap() error { return e.err }

// finishClipboardCopy runs on the UI thread, which also assigns copy IDs.
// Publishing and replacing the staged directory are one queue transition.
func (a *App) finishClipboardCopy(ctx context.Context, t *transferJob, paths []string, err error) error {
	q := &a.transfers
	dir := t.copyDir
	t.copyDir = ""
	if ctx.Err() != nil || t.copyID != q.clipboardID {
		err = context.Canceled
	}
	if err == nil {
		data, writeErr := fileClipboardData(paths, runtime.GOOS)
		if writeErr == nil {
			writeErr = a.plat.WriteClipboardData(data)
		}
		if writeErr != nil {
			err = clipboardWriteError{writeErr}
		}
	}
	if err != nil {
		q.removeClipboardDir(dir)
		return err
	}
	q.removeClipboardDir(q.clipboardDir)
	q.clipboardDir = dir
	return nil
}

func (q *transferQueue) removeClipboardDir(dir string) {
	if dir == "" {
		return
	}
	q.clipboardIO.Go(func() { _ = os.RemoveAll(dir) })
}

// closeClipboardCopies runs after the sessions and their SFTP clients
// have been closed. It also covers jobs whose completion has yet to run.
func (a *App) closeClipboardCopies() {
	q := &a.transfers
	q.nextClipboardCopy()
	q.clipboardIO.Wait()
	if q.clipboardRoot != "" {
		_ = os.RemoveAll(q.clipboardRoot)
	}
	q.clipboardRoot, q.clipboardDir = "", ""
	for _, t := range q.jobs {
		t.copyDir = ""
	}
}

func fileClipboardData(paths []string, goos string) (transfer.Data, error) {
	data, err := transfer.FileData(paths...)
	if err != nil || goos != "linux" || len(paths) == 0 {
		return data, err
	}
	// GNOME Files expects a copy action followed by the file URIs.
	uris, err := data.URLs()
	if err != nil {
		return transfer.Data{}, err
	}
	items := data.Items()
	items[0] = transfer.NewItem(
		transfer.Bytes(transfer.FileList, []byte(uris[0])),
		transfer.Bytes(transfer.URIList, []byte(uris[0])),
		transfer.Bytes(gnomeCopiedFiles, []byte("copy\n"+strings.Join(uris, "\n"))),
	)
	return transfer.New(items...), nil
}
