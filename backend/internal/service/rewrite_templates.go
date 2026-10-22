package service

import "litepanel/internal/model"

// v0.8 伪静态模板(内容按设计文档第四节冻结,不得改动):
// GET /api/v1/sites/rewrite-templates 返回全部 6 项;custom 为前端固定选项,不在列表。

// RewriteTemplate 伪静态模板(契约字段:key/name/description/content)。
type RewriteTemplate struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Content     string `json:"content"`
}

// rewriteTemplates 模板清单(顺序即返回顺序)。
var rewriteTemplates = []RewriteTemplate{
	{
		Key:         "generic",
		Name:        "通用单入口(PHP)",
		Description: "未命中静态文件时统一回退 index.php,适用于普通单入口 PHP 应用",
		Content: `# 未命中静态文件时回退 index.php
@fallback {
	not path /index.php*
	not file
}
rewrite @fallback /index.php`,
	},
	{
		Key:         "wordpress",
		Name:        "WordPress",
		Description: "WordPress 固定链接(wp-admin 静态资源不受影响)",
		Content: `# WordPress 固定链接
@fallback {
	not path /index.php*
	not path /wp-admin*
	not file
}
rewrite @fallback /index.php`,
	},
	{
		Key:         "thinkphp",
		Name:        "ThinkPHP",
		Description: "PATHINFO 回退,未命中静态文件时把路径转为 index.php?s= 参数",
		Content: `# ThinkPHP PATHINFO 回退
@fallback {
	not path /index.php*
	not file
}
rewrite @fallback /index.php?s={path}&{query}`,
	},
	{
		Key:         "laravel",
		Name:        "Laravel",
		Description: "Laravel 公开入口(配合运行目录设为 public)",
		Content: `# Laravel(运行目录设为 public)
@fallback {
	not path /index.php*
	not file
}
rewrite @fallback /index.php`,
	},
	{
		Key:         "typecho",
		Name:        "Typecho",
		Description: "Typecho 固定链接",
		Content: `# Typecho 固定链接
@fallback {
	not path /index.php*
	not file
}
rewrite @fallback /index.php`,
	},
	{
		Key:         "discuz_x3",
		Name:        "Discuz! X3",
		Description: "Discuz! X3 伪静态(论坛列表/帖子/个人空间/归档页 URL 重写)",
		Content: `# Discuz! X3 伪静态
@fallback {
	not path /index.php*
	not path /forum.php*
	not path /portal.php*
	not path /home.php*
	not path /archiver*
	not file
}
rewrite @fallback /index.php

@forumRewrite path_regexp forum ^/forum-(\w+)-([0-9]+)\.html$
rewrite @forumRewrite /forum.php?mod=forumdisplay&fid={re.forum.1}&page={re.forum.2}

@threadRewrite path_regexp thread ^/thread-([0-9]+)-([0-9]+)-([0-9]+)\.html$
rewrite @threadRewrite /forum.php?mod=viewthread&tid={re.thread.1}&extra=page%3D{re.thread.3}&page={re.thread.2}

@spaceRewrite path_regexp space ^/space-(username|uid)-(.+)\.html$
rewrite @spaceRewrite /home.php?mod=space&{re.space.1}={re.space.2}

@archiverRewrite path_regexp archiver ^/archiver/(fid|tid)-([0-9]+)\.html$
rewrite @archiverRewrite /archiver/index.php?action={re.archiver.1}&value={re.archiver.2}`,
	},
}

// RewriteTemplates 全部伪静态模板(返回副本,防调用方修改)。
func RewriteTemplates() []RewriteTemplate {
	out := make([]RewriteTemplate, len(rewriteTemplates))
	copy(out, rewriteTemplates)
	return out
}

// rewriteTemplateByKey 按 key 查模板(生成伪静态片段用)。
func rewriteTemplateByKey(key string) (RewriteTemplate, bool) {
	for _, t := range rewriteTemplates {
		if t.Key == key {
			return t, true
		}
	}
	return RewriteTemplate{}, false
}

// validRewriteNames rewriteName 合法取值:模板 key 集合 + custom(""=未设置,另行允许)。
func validRewriteName(name string) bool {
	if name == "" || name == model.RewriteCustom {
		return true
	}
	_, ok := rewriteTemplateByKey(name)
	return ok
}
