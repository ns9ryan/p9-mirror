// Package bo is the shared shape of the back-office API: the request envelope, the response
// bodies and the error mapping every back-office route uses, so a route's logic only returns data
// or an error.
//
// Wire format (kept from the legacy gateway):
//
//	request   {"code":0,"action":0,"param":{...},"credential":{"token":"..."},"condition":{"page_index":0,"page_size":10}}
//	success   HTTP 200 {"code":1,"msg":"success","data":...}
//	list      HTTP 200 {"code":1,"msg":"success","list":[...],"count":N,"condition":{"page_index":0,"page_size":10}}
//	failure   HTTP 500 {"code":<n>,"msg":"...","data":null}
package bo

import (
	"context"
	"fmt"
	"net/http"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// Response codes. Note the success code is 1 here (the player-facing login route uses 0).
const (
	CodeOK       = 1
	CodeBodyBind = 10001 // the request could not be parsed
	CodeParam    = 10002 // a parameter is invalid, or the caller is not allowed
	CodeInternal = 10003 // the operation failed (legacy CodeRegisterErr / CodeLoginErr)
	CodeUser     = 10005 // legacy CodeGetUserInfoErr
	CodeToken    = 10007 // token missing or invalid (logout)
)

// Error is a failure with the code the client sees. Logic returns it to choose the code;
// any other error becomes CodeInternal.
type Error struct {
	Code int
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

// Fail builds an Error.
func Fail(code int, format string, args ...any) *Error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, args...)}
}

// Body is the response for everything except lists.
type Body struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data any    `json:"data"`
}

// Condition echoes the paging that was applied.
type Condition struct {
	PageIndex int64 `json:"page_index"`
	PageSize  int64 `json:"page_size"`
}

// ListBody is the response for lists. Count is the total number of rows, not the page size.
type ListBody struct {
	Code      int       `json:"code"`
	Msg       string    `json:"msg"`
	List      any       `json:"list"`
	Count     int64     `json:"count"`
	Condition Condition `json:"condition"`
}

// Listing is what a list route's logic returns.
type Listing struct {
	List  any
	Count int64
	Page  Condition // the paging actually applied (after clamping)
}

// Handler adapts a logic function to an HTTP handler: it parses the request, runs fn, and writes
// the back-office envelope. fn returns the "data" value.
func Handler[Req any](fn func(ctx context.Context, req *Req) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req Req
		if err := httpx.Parse(r, &req); err != nil {
			writeError(w, r, CodeBodyBind, err.Error())
			return
		}
		data, err := fn(r.Context(), &req)
		if err != nil {
			writeFailure(w, r, err)
			return
		}
		if h, ok := data.(interface{ ResponseHeaders() map[string]string }); ok { // e.g. login sets x-jwt-token
			for k, v := range h.ResponseHeaders() {
				w.Header().Set(k, v)
			}
		}
		httpx.OkJsonCtx(r.Context(), w, Body{Code: CodeOK, Msg: "success", Data: data})
	}
}

// InfoBody is the response of the few routes that answer under "info" instead of "data". Info is also
// sent with a failure when there is one, so a report survives an error.
type InfoBody struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Info any    `json:"info,omitempty"`
}

// InfoHandler is Handler for routes whose answer is the {code,msg,info} envelope. fn returns the info
// and an error; a non-nil info is included in the failure body too.
func InfoHandler[Req any](fn func(ctx context.Context, req *Req) (info any, err error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req Req
		if err := httpx.Parse(r, &req); err != nil {
			httpx.WriteJsonCtx(r.Context(), w, http.StatusInternalServerError, InfoBody{Code: CodeBodyBind, Msg: err.Error()})
			return
		}
		info, err := fn(r.Context(), &req)
		if err != nil {
			code, msg := CodeInternal, err.Error()
			if e, ok := err.(*Error); ok {
				code, msg = e.Code, e.Msg
			}
			httpx.WriteJsonCtx(r.Context(), w, http.StatusInternalServerError, InfoBody{Code: code, Msg: msg, Info: info})
			return
		}
		httpx.OkJsonCtx(r.Context(), w, InfoBody{Code: CodeOK, Msg: "success", Info: info})
	}
}

// ListHandler is Handler for routes that return a page of rows.
func ListHandler[Req any](fn func(ctx context.Context, req *Req) (*Listing, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req Req
		if err := httpx.Parse(r, &req); err != nil {
			writeError(w, r, CodeBodyBind, err.Error())
			return
		}
		l, err := fn(r.Context(), &req)
		if err != nil {
			writeFailure(w, r, err)
			return
		}
		httpx.OkJsonCtx(r.Context(), w, ListBody{Code: CodeOK, Msg: "success", List: l.List, Count: l.Count, Condition: l.Page})
	}
}

func writeFailure(w http.ResponseWriter, r *http.Request, err error) {
	if e, ok := err.(*Error); ok {
		writeError(w, r, e.Code, e.Msg)
		return
	}
	writeError(w, r, CodeInternal, err.Error())
}

// writeError sends the failure body with HTTP 500, as the legacy gateway did for every failure.
func writeError(w http.ResponseWriter, r *http.Request, code int, msg string) {
	httpx.WriteJsonCtx(r.Context(), w, http.StatusInternalServerError, Body{Code: code, Msg: msg})
}

// Page clamps the requested paging (index from 0, size 1..200, default 10) and returns it with
// the SQL limit and offset.
func Page(index, size int64) (c Condition, limit, offset int64) {
	if index < 0 {
		index = 0
	}
	if size <= 0 {
		size = 10
	}
	if size > 200 {
		size = 200
	}
	return Condition{PageIndex: index, PageSize: size}, size, index * size
}
