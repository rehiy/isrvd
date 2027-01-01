package remote

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"sync"

	"github.com/pkg/sftp"
	"github.com/rehiy/libgo/webssh"

	"isrvd/pkgs/helper"
)

// SFTPListResult SFTP 目录列表结果。
type SFTPListResult = webssh.ListResult

// SFTPList 列出远端目录内容；路径为空或 ~ 时使用工作目录，符号链接附带目标路径。
func (s *Service) SFTPList(ctx context.Context, hostID, dirPath string) (*SFTPListResult, error) {
	conn, closeConn, err := s.sftpConnect(ctx, hostID)
	if err != nil {
		return nil, err
	}
	defer closeConn()
	if dirPath == "" || dirPath == "~" {
		dirPath, err = conn.Getwd()
		if err != nil {
			dirPath = "/"
		}
	}
	entries, err := conn.ReadDirContext(ctx, dirPath)
	if err != nil {
		return nil, fmt.Errorf("读取目录失败: %w", err)
	}
	files := make([]*webssh.FileInfo, 0, len(entries))
	// 按目录顺序追加，慢链路上的符号链接查询仅占用一个并发名额。
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for _, entry := range entries {
		if ctx.Err() != nil {
			break
		}
		file := &webssh.FileInfo{
			Name: entry.Name(), Size: entry.Size(), Mode: entry.Mode().String(),
			ModTime: entry.ModTime().Unix(), IsDir: entry.IsDir(), IsLink: entry.Mode()&os.ModeSymlink != 0,
		}
		files = append(files, file)
		if file.IsLink {
			slots <- struct{}{}
			wg.Go(func() {
				defer func() { <-slots }()
				name := path.Join(dirPath, file.Name)
				if target, err := conn.Stat(name); err == nil {
					file.IsDir = target.IsDir()
				}
				file.LinkTarget, _ = conn.ReadLink(name)
			})
		}
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &SFTPListResult{Path: dirPath, Files: files}, nil
}

// SFTPOpen 打开可取消的远程文件流，调用方负责关闭。
func (s *Service) SFTPOpen(ctx context.Context, hostID, filePath string) (io.ReadCloser, int64, error) {
	conn, closeConn, err := s.sftpConnect(ctx, hostID)
	if err != nil {
		return nil, 0, err
	}
	file, err := conn.Open(filePath)
	if err != nil {
		closeConn()
		return nil, 0, fmt.Errorf("打开文件失败: %w", err)
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < 0 {
		_ = file.Close()
		closeConn()
		if err == nil {
			err = os.ErrInvalid
		}
		return nil, 0, err
	}
	return &sftpFile{ReadCloser: file, closeConn: closeConn}, info.Size(), nil
}

// sftpFile 在关闭文件时一并断开所属的 SSH 连接。
type sftpFile struct {
	io.ReadCloser
	closeConn func()
}

// WriteTo 保留底层 SFTP 文件的并发读取能力，响应层仍负责限制写出长度。
func (f *sftpFile) WriteTo(dst io.Writer) (int64, error) {
	return io.Copy(dst, f.ReadCloser)
}

// Close 依次关闭文件与连接。
func (f *sftpFile) Close() error {
	// 先发送 SFTP 文件句柄关闭请求，再断开承载它的 SSH 连接。
	err := f.ReadCloser.Close()
	f.closeConn()
	return err
}

// SFTPUpload 上传单个文件；上传子目录时先创建远端父目录。
func (s *Service) SFTPUpload(ctx context.Context, hostID, dirPath string, file io.Reader, relativePath string, size int64) error {
	return s.withSFTP(ctx, hostID, func(conn *sftp.Client) error {
		dest := path.Join(dirPath, relativePath)
		if dir := path.Dir(dest); dir != "/" && dir != "." && dir != dirPath {
			if err := conn.MkdirAll(dir); err != nil {
				return err
			}
		}
		return s.sftpWrite(ctx, hostID, conn, dest, file, size, false)
	})
}

// SFTPDelete 删除远端文件或目录；recursive 为 true 时递归删除。
func (s *Service) SFTPDelete(ctx context.Context, hostID, targetPath string, recursive bool) error {
	return s.withSFTP(ctx, hostID, func(conn *sftp.Client) error {
		if recursive {
			return conn.RemoveAll(targetPath)
		}
		return conn.Remove(targetPath)
	})
}

// SFTPMkdir 递归创建远端目录。
func (s *Service) SFTPMkdir(ctx context.Context, hostID, dirPath string) error {
	return s.withSFTP(ctx, hostID, func(conn *sftp.Client) error { return conn.MkdirAll(dirPath) })
}

// SFTPRename 重命名或移动远端文件或目录。
func (s *Service) SFTPRename(ctx context.Context, hostID, oldPath, newPath string) error {
	return s.withSFTP(ctx, hostID, func(conn *sftp.Client) error { return conn.Rename(oldPath, newPath) })
}

// SFTPChmod 修改远端文件权限。
func (s *Service) SFTPChmod(ctx context.Context, hostID, targetPath string, mode os.FileMode) error {
	return s.withSFTP(ctx, hostID, func(conn *sftp.Client) error { return conn.Chmod(targetPath, mode) })
}

// SFTPChown 修改远端文件的属主和属组。
func (s *Service) SFTPChown(ctx context.Context, hostID, targetPath string, uid, gid int) error {
	return s.withSFTP(ctx, hostID, func(conn *sftp.Client) error { return conn.Chown(targetPath, uid, gid) })
}

// SFTPRead 读取远端可编辑文本文件；超过大小上限或为二进制内容时返回错误。
func (s *Service) SFTPRead(ctx context.Context, hostID, filePath string) (string, error) {
	file, size, err := s.SFTPOpen(ctx, hostID, filePath)
	if err != nil {
		return "", err
	}
	defer file.Close()
	if size > helper.MaxEditableFileBytes {
		return "", helper.ErrTooLarge
	}
	buf := &helper.EditBuffer{}
	_, err = io.Copy(buf, file)
	if buf.Exceeded() {
		return "", helper.ErrTooLarge
	}
	if err != nil {
		return "", err
	}
	if !helper.IsEditableTextBytes(buf.Bytes()) {
		return "", helper.ErrBinary
	}
	return buf.String(), nil
}

// SFTPWrite 写入远端文本文件，覆盖已有内容。
func (s *Service) SFTPWrite(ctx context.Context, hostID, filePath, content string) error {
	return s.writeSFTPText(ctx, hostID, filePath, content, false)
}

// SFTPCreateOnly 仅在远端文件不存在时写入文本内容。
func (s *Service) SFTPCreateOnly(ctx context.Context, hostID, filePath, content string) error {
	return s.writeSFTPText(ctx, hostID, filePath, content, true)
}

// writeSFTPText 写入文本文件，createOnly 时不覆盖已有文件。
func (s *Service) writeSFTPText(ctx context.Context, hostID, filePath, content string, createOnly bool) error {
	return s.withSFTP(ctx, hostID, func(conn *sftp.Client) error {
		return s.sftpWrite(ctx, hostID, conn, filePath, strings.NewReader(content), int64(len(content)), createOnly)
	})
}

// SFTPDirSize 递归累计远端目录中普通文件的总大小，不包含目录与符号链接。
func (s *Service) SFTPDirSize(ctx context.Context, hostID, dirPath string) (int64, error) {
	var size int64
	err := s.withSFTP(ctx, hostID, func(conn *sftp.Client) error {
		walker := conn.Walk(dirPath)
		for walker.Step() {
			if err := walker.Err(); err != nil {
				return err
			}
			info := walker.Stat()
			if info != nil && !info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
				size += info.Size()
			}
		}
		return nil
	})
	return size, err
}
