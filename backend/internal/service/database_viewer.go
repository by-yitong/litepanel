// v0.5 多用户接线适配层(MySQL 管理):api 层审计挂钩需要按 id 读取服务器定义,
// 以同包扩展方法暴露既有 dbGetServer,不改六模块 service 内部逻辑。
package service

import "litepanel/internal/model"

// GetServer 按 id 查询数据库服务器,不存在返回 404。
func (s *DatabaseService) GetServer(id uint) (*model.DbServer, error) {
	return s.dbGetServer(id)
}
