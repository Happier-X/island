package update

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Progress struct {
	Downloaded, Total int64
	BytesPerSecond    float64
}

var downloadLock sync.Mutex
var errDigest = errors.New("更新包 SHA-256 不匹配")

func Verify(path string, size int64, digest string) error {
	if !validDigest(digest) || size <= 0 || size > maxAssetSize {
		return errors.New("更新包校验参数无效")
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, size+1))
	if err != nil {
		return err
	}
	if n != size || !strings.EqualFold(fmt.Sprintf("%x", hash.Sum(nil)), digest) {
		return errDigest
	}
	return nil
}

func (s *Service) Download(ctx context.Context, release Release, directory string, progress func(Progress)) (string, error) {
	downloadLock.Lock()
	defer downloadLock.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !validDigest(release.SHA256) || release.Size <= 0 || release.Size > maxAssetSize {
		return "", errors.New("缺少可信的更新包校验信息")
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return "", err
	}
	ready := filepath.Join(directory, release.SHA256+".ready")
	part := filepath.Join(directory, release.SHA256+".part")
	if Verify(ready, release.Size, release.SHA256) == nil {
		emitProgress(progress, release.Size, release.Size, 0)
		return ready, nil
	}
	if Verify(part, release.Size, release.SHA256) == nil {
		return ready, os.Rename(part, ready)
	}
	var last error
	for _, candidate := range s.sources(ctx, release) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		s.log("下载更新包：%s", candidate)
		attempt, cancel := context.WithTimeout(ctx, DownloadLimit)
		err := s.downloadVerified(attempt, candidate, part, release, progress)
		cancel()
		if err == nil {
			s.log("更新包 SHA-256 校验通过：%s", release.Version)
			return ready, os.Rename(part, ready)
		}
		last = err
		s.log("更新源失败，尝试下一源：%s (%v)", candidate, err)
	}
	return "", fmt.Errorf("所有更新源均不可用：%w", last)
}

func (s *Service) downloadVerified(ctx context.Context, candidate, part string, release Release, progress func(Progress)) error {
	info, _ := os.Stat(part)
	resuming := info != nil && info.Size() > 0 && info.Size() < release.Size
	for {
		err := s.downloadFrom(ctx, candidate, part, release.Size, progress)
		if err == nil {
			err = Verify(part, release.Size, release.SHA256)
		}
		if !errors.Is(err, errDigest) {
			return err
		}
		if removeErr := os.Remove(part); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return errors.Join(err, removeErr)
		}
		if !resuming || ctx.Err() != nil {
			return err
		}
		s.log("续传校验失败，从头下载：%s", candidate)
		resuming = false
	}
}

func (s *Service) downloadFrom(ctx context.Context, candidate, part string, total int64, progress func(Progress)) error {
	var offset int64
	if info, err := os.Stat(part); err == nil && info.Size() < total {
		offset = info.Size()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, candidate, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept-Encoding", "identity")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	response, err := s.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if strings.Contains(response.Header.Get("Content-Type"), "text/html") {
		return errors.New("镜像返回了网页")
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	switch response.StatusCode {
	case http.StatusOK:
		offset = 0
	case http.StatusPartialContent:
		if response.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", offset, total-1, total) {
			return errors.New("断点续传范围不匹配")
		}
		flags = os.O_WRONLY | os.O_CREATE | os.O_APPEND
	default:
		return fmt.Errorf("下载返回 HTTP %d", response.StatusCode)
	}
	remaining := total - offset
	if response.ContentLength >= 0 && response.ContentLength != remaining {
		return errors.New("下载大小与发布信息不符")
	}
	file, err := os.OpenFile(part, flags, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	r := &progressReader{reader: io.LimitReader(response.Body, remaining+1), start: time.Now(),
		offset: offset, total: total, emit: progress}
	emitProgress(progress, offset, total, 0)
	n, err := io.Copy(file, r)
	if err != nil {
		return err
	}
	if n > remaining {
		return errDigest
	}
	if n != remaining {
		return io.ErrUnexpectedEOF
	}
	emitProgress(progress, total, total, float64(n)/max(time.Since(r.start).Seconds(), 0.001))
	return file.Close()
}

type progressReader struct {
	reader               io.Reader
	start, last          time.Time
	offset, total, count int64
	emit                 func(Progress)
}

func (r *progressReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.count += int64(n)
	now := time.Now()
	if n != 0 && now.Sub(r.last) >= 180*time.Millisecond {
		emitProgress(r.emit, min(r.total, r.offset+r.count), r.total, float64(r.count)/max(now.Sub(r.start).Seconds(), 0.001))
		r.last = now
	}
	return n, err
}

func emitProgress(fn func(Progress), downloaded, total int64, speed float64) {
	if fn != nil {
		fn(Progress{downloaded, total, speed})
	}
}
