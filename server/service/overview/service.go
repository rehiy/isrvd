// Package overview 提供启动探测、版本检查和程序升级服务。
package overview

// Service 概览业务服务
type Service struct{}

// NewService 创建概览业务服务
func NewService() *Service {
	return &Service{}
}
