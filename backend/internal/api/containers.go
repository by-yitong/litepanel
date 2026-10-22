package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
	"litepanel/internal/service"
)

func (s *Server) listContainers(c *gin.Context) {
	items, err := s.Panel.Docker.ListContainers()
	if err != nil {
		respondErr(c, err)
		return
	}
	// v0.6:普通用户仅见带自己归属标签的容器(无标签容器仅 admin 可见);
	// v0.7:被共享(view)给自己的容器也可见,标记 shared=true。
	if viewer := viewerFrom(c); !viewer.IsAdmin {
		shared := s.Panel.Shares.PermIndex(viewer)
		owned := items[:0]
		for _, it := range items {
			if it.Owner == viewer.Username {
				owned = append(owned, it)
				continue
			}
			if perms, hit := shared[model.ShareResContainer+":"+it.ID]; hit && perms.View {
				it.Shared = true
				owned = append(owned, it)
			}
		}
		items = owned
	}
	if items == nil {
		items = []service.ContainerItem{}
	}
	ok(c, items)
}

// containerPerms 容器对当前 viewer 的有效权限(v0.7 改造自 containerOwned):
// admin → 全 true;归属人(标签命中)→ 全 true;被共享 → 共享权限(view 恒有);
// 不存在或无任何权限 → 404 容器不存在或无权访问。docker 列表失败时已写响应并返回 false。
func (s *Server) containerPerms(c *gin.Context, id string) (service.SharePerms, bool) {
	viewer := viewerFrom(c)
	if viewer.IsAdmin {
		return service.SharePerms{View: true, Manage: true, Delete: true}, true
	}
	items, err := s.Panel.Docker.ListContainers()
	if err != nil {
		respondErr(c, err)
		return service.SharePerms{}, false
	}
	for _, it := range items {
		if it.ID != id {
			continue
		}
		if it.Owner == viewer.Username {
			return service.SharePerms{View: true, Manage: true, Delete: true}, true
		}
		perms := s.Panel.Shares.PermFor(viewer, model.ShareResContainer, id)
		if perms.View {
			return perms, true
		}
		break
	}
	fail(c, http.StatusNotFound, "容器不存在或无权访问")
	return service.SharePerms{}, false
}

func (s *Server) operateContainer(c *gin.Context) {
	id := c.Param("id")
	if id == "" {
		fail(c, http.StatusBadRequest, "缺少容器 id")
		return
	}
	var req containerOperationRequest
	if !bindJSON(c, &req) {
		return
	}
	perms, allowed := s.containerPerms(c, id)
	if !allowed {
		return
	}
	// v0.7:启停/重启需 manage,删除需 delete;归属人/admin 恒全权限
	switch req.Operation {
	case "start", "stop", "restart":
		if !perms.Manage {
			fail(c, http.StatusForbidden, "共享权限不足")
			return
		}
	case "remove":
		if !perms.Delete {
			fail(c, http.StatusForbidden, "共享权限不足")
			return
		}
	}
	if err := s.Panel.Docker.Operate(id, req.Operation); err != nil {
		respondErr(c, err)
		return
	}
	switch req.Operation {
	case "start", "stop", "restart", "remove":
		s.audit(c, "container."+req.Operation, "container", nil, id, "")
	}
	ok(c, gin.H{"ok": true})
}

func (s *Server) containerLogs(c *gin.Context) {
	id := c.Param("id")
	if id == "" {
		fail(c, http.StatusBadRequest, "缺少容器 id")
		return
	}
	if !s.Panel.Docker.Info().Installed {
		fail(c, http.StatusBadRequest, "未安装 Docker")
		return
	}
	// v0.7:归属人/被共享者(view 及以上)可读日志
	if _, allowed := s.containerPerms(c, id); !allowed {
		return
	}
	text, err := s.Panel.Docker.LogsText(id, queryTail(c))
	if err != nil {
		respondErr(c, err)
		return
	}
	c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(text))
}
