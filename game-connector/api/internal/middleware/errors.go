// ErrorHandler shapes error responses to match what existing callers expect.
package middleware

import (
	"context"
	"net/http"

	"oa.98ent.com/p9/game-connector/pkg/core/launch"
)

// ErrorHandler is registered once with httpx.SetErrorHandlerCtx.
//
// Today it only sees request-parsing failures: the login logic reports every business
// failure inside its own envelope. The legacy gateway answered an unparsable body with
// HTTP 200 and code 10001, so callers keyed on that keep working.
//
// ponytail: go-zero's error handler is global. Vendor wallet callbacks each need their own
// error body, so they must write responses themselves (custom handler template) instead of
// returning errors through here.
func ErrorHandler(_ context.Context, err error) (int, any) {
	return http.StatusOK, launch.Response{Code: launch.CodeBodyBind, Msg: "请求参数格式错误: " + err.Error()}
}
