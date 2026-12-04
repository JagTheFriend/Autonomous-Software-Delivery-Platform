package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"
)

const ownerKey = "asdp.owner_id"

func (s *Server) auth(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		header := c.Request().Header.Get(echo.HeaderAuthorization)
		const prefix = "Bearer "
		if !strings.HasPrefix(header, prefix) {
			return echo.NewHTTPError(http.StatusUnauthorized, "missing bearer token")
		}
		token := strings.TrimSpace(strings.TrimPrefix(header, prefix))
		got := sha256.Sum256([]byte(token))
		want := sha256.Sum256([]byte(s.cfg.APIToken))
		if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			return echo.NewHTTPError(http.StatusUnauthorized, "invalid token")
		}
		c.Set(ownerKey, s.cfg.OwnerID)
		return next(c)
	}
}

func ownerID(c *echo.Context) string {
	id, _ := c.Get(ownerKey).(string)
	return id
}
