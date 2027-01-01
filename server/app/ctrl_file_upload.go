package app

import (
	"mime/multipart"
	"net/http"

	"github.com/gin-gonic/gin"

	"isrvd/server/config"
)

// 上传入口与表单解析放在同一文件，供 OpenAPI 生成器跟进 multipart 字段。
func (app *App) dockerContainerFileUpload(c *gin.Context) {
	id := c.Param("id")
	uploadFileBatch(c, http.StatusInternalServerError, func(dirPath, fileName string, file multipart.File, size int64) error {
		return app.dockerSvc.ContainerFileUpload(c.Request.Context(), id, dirPath, fileName, file, size)
	})
}

// remoteSFTPUpload SFTP 上传文件
func (app *App) remoteSFTPUpload(c *gin.Context) {
	id := c.Param("id")
	uploadFileBatch(c, http.StatusBadRequest, func(dirPath, fileName string, file multipart.File, size int64) error {
		return app.remoteSvc.SFTPUpload(c.Request.Context(), id, dirPath, file, fileName, size)
	})
}

// ─── 辅助函数 ───

// uploadFileBatch 处理各文件后端共用的批量上传：限制请求体大小、解析表单并逐个交给 upload 写入。
func uploadFileBatch(c *gin.Context, errStatus int, upload func(dirPath, fileName string, file multipart.File, size int64) error) {
	dirPath, ok := queryPath(c)
	if !ok {
		return
	}
	maxSize := config.Current().Server.MaxUploadSize
	if c.Request.ContentLength > maxSize {
		respondError(c, http.StatusBadRequest, "文件大小超过限制")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSize)
	if err := parseUploadForm(c); err != nil {
		respondError(c, http.StatusBadRequest, "解析上传表单失败: "+err.Error())
		return
	}
	defer c.Request.MultipartForm.RemoveAll()
	files := c.Request.MultipartForm.File["file"]
	if len(files) == 0 {
		respondError(c, http.StatusBadRequest, "未找到上传文件")
		return
	}

	// 目录上传的 relativePath 与 file 一一对应；缺失时沿用文件名。
	relativePaths := c.Request.MultipartForm.Value["relativePath"]
	for i, header := range files {
		fileName := header.Filename
		if i < len(relativePaths) && relativePaths[i] != "" {
			fileName = relativePaths[i]
		}
		file, err := header.Open()
		if err != nil {
			respondError(c, http.StatusBadRequest, "打开文件失败: "+err.Error())
			return
		}
		err = upload(dirPath, fileName, file, header.Size)
		file.Close()
		if err != nil {
			respondError(c, errStatus, err.Error())
			return
		}
	}
	respondSuccess(c, "上传成功", nil)
}

// parseUploadForm 解析上传表单，请求已取消时优先返回取消原因。
func parseUploadForm(c *gin.Context) error {
	err := c.Request.ParseMultipartForm(32 << 20)
	if canceled := c.Request.Context().Err(); canceled != nil {
		return canceled
	}
	return err
}
