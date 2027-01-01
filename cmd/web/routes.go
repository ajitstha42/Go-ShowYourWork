package main

import (
	"io/fs"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/ajitstha42/go-showyourwork/ui"
)

// routes builds a fresh gin engine and registers every route on it.
// Building a new engine per call keeps tests isolated and avoids a global.
func (app *application) routes() *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery(), app.securityHeaders, app.csrf, app.loadSession)

	r.GET("/", app.home)
	r.GET("/signup", app.signupForm)
	r.POST("/signup", app.signupPost)
	r.GET("/login", app.loginForm)
	r.POST("/login", app.loginPost)
	r.POST("/logout", app.logoutPost)
	r.GET("/account", app.requireAuth, app.account)

	r.GET("/projects", app.listProjects)
	r.GET("/projects/new", app.requireRole(roleRecruitee), app.newProjectForm)
	r.POST("/projects", app.requireRole(roleRecruitee), app.createProjectPost)
	r.GET("/projects/:id", app.viewProject)
	r.GET("/projects/:id/contact", app.requireRole(roleRecruiter), app.contactForm)
	r.POST("/projects/:id/contact", app.requireRole(roleRecruiter), app.contactPost)
	r.GET("/projects/:id/edit", app.requireRole(roleRecruitee), app.requireProjectOwner, app.editProjectForm)
	r.POST("/projects/:id/edit", app.requireRole(roleRecruitee), app.requireProjectOwner, app.updateProjectPost)
	r.POST("/projects/:id/delete", app.requireRole(roleRecruitee), app.requireProjectOwner, app.deleteProjectPost)
	r.POST("/projects/:id/media", app.requireRole(roleRecruitee), app.requireProjectOwner, app.uploadMediaPost)
	r.POST("/media/:id/delete", app.requireRole(roleRecruitee), app.deleteMediaPost)
	r.GET("/media/:id", app.serveMedia)

	r.GET("/conversations", app.requireAuth, app.conversations)
	r.GET("/conversations/:id", app.requireAuth, app.viewConversation)
	r.GET("/conversations/:id/messages", app.requireAuth, app.conversationMessages)
	r.GET("/conversations/:id/ws", app.requireAuth, app.conversationSocket)
	r.POST("/conversations/:id/messages", app.requireAuth, app.sendMessage)
	r.POST("/projects/:id/conversations", app.requireRole(roleRecruiter), app.startConversation)

	r.GET("/healthz", healthz)
	r.GET("/readyz", app.readyz)

	staticFS, err := fs.Sub(ui.Files, "static")
	if err != nil {
		panic(err) // static/ is embedded at compile time
	}
	r.GET("/static/*filepath", gin.WrapH(http.StripPrefix("/static/", http.FileServerFS(staticFS))))

	return r
}

func (app *application) home(c *gin.Context) {
	app.render(c, http.StatusOK, "home.tmpl", templateData{})
}

// healthz reports that the process is up and serving requests.
func healthz(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// readyz reports whether the database is reachable.
func (app *application) readyz(c *gin.Context) {
	if _, err := app.queries.Ping(c.Request.Context()); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}
