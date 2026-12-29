package api

import (
	"github.com/gin-gonic/gin"

	"litepanel/internal/service"
)

// Docker 管理扩展 handler(全部 admin-only,契约见 docs/api/docker.md)。

type dockerImagePullRequest struct {
	Image      string `json:"image"`
	RegistryID uint   `json:"registryId"`
}

type dockerNetworkCreateRequest struct {
	Name   string `json:"name"`
	Driver string `json:"driver"`
}

type dockerVolumeCreateRequest struct {
	Name string `json:"name"`
}

type dockerComposeContentRequest struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

type dockerComposeOperationRequest struct {
	Operation string `json:"operation"`
}

type dockerRegistryCreateRequest struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	Username string `json:"username"`
	Password string `json:"password"`
	Auth     bool   `json:"auth"`
}

// GET /api/v1/docker/status(登录即可:installed/version/compose)
func (s *Server) dockerStatus(c *gin.Context) {
	ok(c, s.Panel.Docker.Info())
}

// POST /api/v1/docker/install(admin-only:可视化安装 Docker Engine + Compose)
func (s *Server) dockerInstall(c *gin.Context) {
	task, err := s.Panel.DockerExtra.Install(viewerFrom(c))
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "docker.install", "component", nil, "docker", "")
	ok(c, gin.H{"taskId": task.ID})
}

// GET /api/v1/docker/images
func (s *Server) dockerImages(c *gin.Context) {
	installed, compose, items, err := s.Panel.DockerExtra.ListImages()
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, gin.H{"installed": installed, "compose": compose, "images": items})
}

// DELETE /api/v1/docker/images/:ref
func (s *Server) dockerImageRemove(c *gin.Context) {
	ref := c.Param("ref")
	if err := s.Panel.DockerExtra.RemoveImage(ref); err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "docker.image.remove", "image", nil, ref, "")
	ok(c, gin.H{"ok": true})
}

// POST /api/v1/docker/images/pull
func (s *Server) dockerImagePull(c *gin.Context) {
	var req dockerImagePullRequest
	if !bindJSON(c, &req) {
		return
	}
	task, ref, err := s.Panel.DockerExtra.PullImage(viewerFrom(c), req.Image, req.RegistryID)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "docker.image.pull", "image", nil, ref, "")
	ok(c, gin.H{"taskId": task.ID})
}

// GET /api/v1/docker/networks
func (s *Server) dockerNetworks(c *gin.Context) {
	items, err := s.Panel.DockerExtra.ListNetworks()
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, items)
}

// POST /api/v1/docker/networks
func (s *Server) dockerNetworkCreate(c *gin.Context) {
	var req dockerNetworkCreateRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := s.Panel.DockerExtra.CreateNetwork(req.Name, req.Driver); err != nil {
		respondErr(c, err)
		return
	}
	driver := req.Driver
	if driver == "" {
		driver = "bridge"
	}
	s.audit(c, "docker.network.create", "network", nil, req.Name, "driver="+driver)
	ok(c, gin.H{"ok": true})
}

// DELETE /api/v1/docker/networks/:name
func (s *Server) dockerNetworkRemove(c *gin.Context) {
	name := c.Param("name")
	if err := s.Panel.DockerExtra.RemoveNetwork(name); err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "docker.network.remove", "network", nil, name, "")
	ok(c, gin.H{"ok": true})
}

// GET /api/v1/docker/volumes
func (s *Server) dockerVolumes(c *gin.Context) {
	items, err := s.Panel.DockerExtra.ListVolumes()
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, items)
}

// POST /api/v1/docker/volumes
func (s *Server) dockerVolumeCreate(c *gin.Context) {
	var req dockerVolumeCreateRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := s.Panel.DockerExtra.CreateVolume(req.Name); err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "docker.volume.create", "volume", nil, req.Name, "")
	ok(c, gin.H{"ok": true})
}

// DELETE /api/v1/docker/volumes/:name
func (s *Server) dockerVolumeRemove(c *gin.Context) {
	name := c.Param("name")
	if err := s.Panel.DockerExtra.RemoveVolume(name); err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "docker.volume.remove", "volume", nil, name, "")
	ok(c, gin.H{"ok": true})
}

// GET /api/v1/docker/compose/projects
func (s *Server) dockerComposeProjects(c *gin.Context) {
	available, projects := s.Panel.DockerExtra.ListComposeProjects()
	ok(c, gin.H{"composeAvailable": available, "projects": projects})
}

// GET /api/v1/docker/compose/:name
func (s *Server) dockerComposeGet(c *gin.Context) {
	project, content, err := s.Panel.DockerExtra.GetComposeProject(c.Param("name"))
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, gin.H{"name": project.Name, "content": content})
}

// POST /api/v1/docker/compose
func (s *Server) dockerComposeCreate(c *gin.Context) {
	var req dockerComposeContentRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := s.Panel.DockerExtra.CreateCompose(req.Name, req.Content); err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "docker.compose.create", "compose", nil, req.Name, "")
	ok(c, gin.H{"ok": true})
}

// PUT /api/v1/docker/compose/:name
func (s *Server) dockerComposeUpdate(c *gin.Context) {
	name := c.Param("name")
	var req dockerComposeContentRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := s.Panel.DockerExtra.UpdateCompose(name, req.Content); err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "docker.compose.update", "compose", nil, name, "")
	ok(c, gin.H{"ok": true})
}

// POST /api/v1/docker/compose/:name/operations
func (s *Server) dockerComposeOperate(c *gin.Context) {
	name := c.Param("name")
	var req dockerComposeOperationRequest
	if !bindJSON(c, &req) {
		return
	}
	task, err := s.Panel.DockerExtra.ComposeOperate(viewerFrom(c), name, req.Operation)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "docker.compose.operate", "compose", nil, name, req.Operation)
	ok(c, gin.H{"taskId": task.ID})
}

// DELETE /api/v1/docker/compose/:name
func (s *Server) dockerComposeDelete(c *gin.Context) {
	name := c.Param("name")
	if err := s.Panel.DockerExtra.DeleteCompose(name); err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "docker.compose.delete", "compose", nil, name, "")
	ok(c, gin.H{"ok": true})
}

// GET /api/v1/docker/registries
func (s *Server) dockerRegistries(c *gin.Context) {
	items, err := s.Panel.DockerExtra.ListRegistries()
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, items)
}

// POST /api/v1/docker/registries
func (s *Server) dockerRegistryCreate(c *gin.Context) {
	var req dockerRegistryCreateRequest
	if !bindJSON(c, &req) {
		return
	}
	reg, err := s.Panel.DockerExtra.CreateRegistry(service.RegistryInput{
		Name:     req.Name,
		URL:      req.URL,
		Username: req.Username,
		Password: req.Password,
		Auth:     req.Auth,
	})
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "docker.registry.create", "registry", nil, reg.Name, reg.URL)
	ok(c, reg)
}

// DELETE /api/v1/docker/registries/:id
func (s *Server) dockerRegistryDelete(c *gin.Context) {
	id, okID := paramID(c)
	if !okID {
		return
	}
	reg, err := s.Panel.DockerExtra.DeleteRegistry(id)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "docker.registry.delete", "registry", nil, reg.Name, reg.URL)
	ok(c, gin.H{"ok": true})
}

// GET /api/v1/docker/info
func (s *Server) dockerInfo(c *gin.Context) {
	ok(c, s.Panel.DockerExtra.InfoDetail())
}
