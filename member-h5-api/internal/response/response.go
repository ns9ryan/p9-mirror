package response

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"oa.98ent.com/p9/common/xerr"
)

// Response 统一响应结构
type Response struct {
	Code int         `json:"code"`
	Msg  string      `json:"msg"`
	Data interface{} `json:"data"`
}

// Success 返回成功响应
func Success(ctx context.Context, w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	resp := Response{
		Code: 0,
		Msg:  "success",
		Data: data,
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// Error 返回错误响应
func Error(ctx context.Context, w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")

	code := 500
	msg := "internal server error"

	// 处理 xerr 错误
	var xe *xerr.Error
	if errors.As(err, &xe) && xe != nil {
		code = xe.Status
		msg = xe.Message
		w.WriteHeader(http.StatusOK) // 应用层错误返回 200
		resp := Response{
			Code: code,
			Msg:  msg,
			Data: nil,
		}
		_ = json.NewEncoder(w).Encode(resp)
		return
	}

	// 处理 gRPC 错误
	if st, ok := status.FromError(err); ok {
		switch st.Code() {
		case codes.InvalidArgument:
			code = 400
			msg = st.Message()
		case codes.NotFound:
			code = 404
			msg = st.Message()
		case codes.Internal:
			code = 500
			msg = st.Message()
		default:
			code = 500
			msg = st.Message()
		}
		w.WriteHeader(http.StatusOK)
		resp := Response{
			Code: code,
			Msg:  msg,
			Data: nil,
		}
		_ = json.NewEncoder(w).Encode(resp)
		return
	}

	// 默认错误
	w.WriteHeader(http.StatusOK)
	resp := Response{
		Code: code,
		Msg:  err.Error(),
		Data: nil,
	}
	_ = json.NewEncoder(w).Encode(resp)
}
