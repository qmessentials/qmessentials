package routers

import (
	"github.com/gin-gonic/gin"
	"github.com/qmessentials/qmessentials/apigw/internal/auth"
)

const authenticatedUserIDKey = "userID"

func authenticateSession(sessions auth.Sessions) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, err := sessionToken(c)
		if err != nil {
			sessionError(c, err)
			c.Abort()
			return
		}
		userID, err := sessions.Validate(c.Request.Context(), token)
		if err != nil {
			sessionError(c, err)
			c.Abort()
			return
		}
		c.Set(authenticatedUserIDKey, userID)
		c.Next()
	}
}
