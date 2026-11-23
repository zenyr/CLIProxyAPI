package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func (s *Server) pluginFrontendNoRoute(c *gin.Context) {
	if s.pluginHost == nil || !s.pluginHost.HasFrontendRoute(c.Request.Method, c.Request.URL.Path) {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	if c.Request.Body != nil {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	}
	accessAuthMiddlewareWithRequirement(s.accessManager, false, true)(c)
	if c.IsAborted() {
		return
	}
	if s.pluginHost.ServeFrontendHTTP(c.Writer, c.Request) {
		c.Abort()
		return
	}
	c.AbortWithStatus(http.StatusNotFound)
}
