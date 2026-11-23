package api

import (
	"github.com/gin-gonic/gin"
	"net/http"
)

func (s *Server) pluginFrontendNoRoute(c *gin.Context) {
	if s.pluginHost == nil {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	if c.Request.Body != nil {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	}
	AuthMiddleware(s.accessManager)(c)
	if c.IsAborted() {
		return
	}
	if s.pluginHost.ServeFrontendHTTP(c.Writer, c.Request) {
		c.Abort()
		return
	}
	c.AbortWithStatus(http.StatusNotFound)
}
