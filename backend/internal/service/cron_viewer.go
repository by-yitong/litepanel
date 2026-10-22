// v0.5 多用户接线适配层(计划任务):api 层审计挂钩需要按 id 读取任务定义,
// 以同包扩展方法暴露既有 cronGet,不改六模块 service 内部逻辑。
package service

import "litepanel/internal/model"

// GetJob 按 id 查询计划任务,不存在返回 404。
func (s *CronService) GetJob(id uint) (*model.CronJob, error) {
	return s.cronGet(id)
}
