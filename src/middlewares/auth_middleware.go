package middlewares

import (
	"go-fcontrol-api/src/services"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const userIDContextKey = "user_id"

// RequireAuth valida o Bearer token e grava o user_id no contexto. Sem token válido responde 401.
func RequireAuth(tokens *services.TokenService) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok || raw == "" {
			abortUnauthorized(c)
			return
		}

		userID, err := tokens.ParseAccess(raw)
		if err != nil {
			abortUnauthorized(c)
			return
		}

		c.Set(userIDContextKey, userID)
		c.Next()
	}
}

// CurrentUserID devolve o user_id autenticado pelo RequireAuth.
func CurrentUserID(c *gin.Context) (bson.ObjectID, bool) {
	value, ok := c.Get(userIDContextKey)
	if !ok {
		return bson.ObjectID{}, false
	}
	id, ok := value.(bson.ObjectID)
	return id, ok
}

func abortUnauthorized(c *gin.Context) {
	c.Header("WWW-Authenticate", "Bearer")
	c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
}
