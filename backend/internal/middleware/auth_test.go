package middleware

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"speakwhat/internal/auth"
	"testing"
	"time"
)

func TestAccessAndRoomTokenSeparation(t *testing.T) {
	access, err := auth.GenerateAccessToken("test-secret", "user", "name", "nick", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	room, err := auth.GenerateRoomToken("test-secret", "user", "name", "nick", "room", "host", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.GET("/", Auth("test-secret"), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	for _, tc := range []struct {
		name, token string
		want        int
	}{{"access", access, 204}, {"room", room, 401}} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/", nil)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			if res.Code != tc.want {
				t.Fatalf("got %d want %d", res.Code, tc.want)
			}
		})
	}
}
