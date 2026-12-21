package query

import (
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"github.com/zeromicro/go-zero/rest/httpx"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Claims struct {
	Realm    string `json:"realm"`
	SiteCode string `json:"siteCode"`
}

type Handler struct {
	Store         Store
	ResolveClaims func(*http.Request) (*Claims, error)
}

var sitePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

func OperatorCodeParam(values url.Values) (string, error) {
	code, legacy := values.Get("operatorCode"), values.Get("siteCode")
	if code != "" && legacy != "" && code != legacy {
		return "", errors.New("operatorCode and siteCode must match")
	}
	if code == "" {
		code = legacy
	}
	if code != "" && !sitePattern.MatchString(code) {
		return "", errors.New("invalid operatorCode")
	}
	return code, nil
}

func (h Handler) claims(w http.ResponseWriter, r *http.Request) (*Claims, bool) {
	w.Header().Set("Cache-Control", "no-store")
	if h.Store == nil {
		http.Error(w, "audit query unavailable", http.StatusServiceUnavailable)
		return nil, false
	}
	if h.ResolveClaims == nil {
		http.Error(w, "audit identity unavailable", http.StatusServiceUnavailable)
		return nil, false
	}
	claims, err := h.ResolveClaims(r)
	if err != nil || claims == nil {
		code := http.StatusUnauthorized
		if status.Code(err) == codes.PermissionDenied {
			code = http.StatusForbidden
		}
		http.Error(w, "audit identity required", code)
		return nil, false
	}
	return claims, true
}

func scopedSite(claims *Claims, requested string) (string, bool) {
	if claims.Realm == "PLATFORM" {
		return requested, true
	}
	if requested != "" && requested != claims.SiteCode {
		return "", false
	}
	return claims.SiteCode, true
}

func (h Handler) QueryEvents(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.claims(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	requested, err := OperatorCodeParam(q)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	site, ok := scopedSite(claims, requested)
	if !ok {
		http.Error(w, "site access denied", http.StatusForbidden)
		return
	}
	if claims.Realm == "OPERATOR" && q.Get("realm") == "PLATFORM" {
		http.Error(w, "site access denied", http.StatusForbidden)
		return
	}
	filter, err := parseFilter(q)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	filter.SiteCode = site
	result, err := h.Store.List(r.Context(), filter)
	if err != nil {
		http.Error(w, "query audit events failed", http.StatusInternalServerError)
		return
	}
	for i := range result.Items {
		result.Items[i].ChangeDescription = changeDescription(result.Items[i])
	}
	httpx.OkJsonCtx(r.Context(), w, result)
}

func (h Handler) GetEvent(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.claims(w, r)
	if !ok {
		return
	}
	requested, err := OperatorCodeParam(r.URL.Query())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	site, ok := scopedSite(claims, requested)
	if !ok {
		http.Error(w, "site access denied", http.StatusForbidden)
		return
	}
	var path struct {
		EventID string `path:"eventId"`
	}
	if err := httpx.ParsePath(r, &path); err != nil {
		http.Error(w, "invalid eventId", http.StatusBadRequest)
		return
	}
	id, err := parseID(path.EventID)
	if err != nil {
		http.Error(w, "invalid eventId", http.StatusBadRequest)
		return
	}
	result, err := h.Store.Get(r.Context(), id, site)
	switch {
	case errors.Is(err, ErrNotFound):
		http.Error(w, "event not found", http.StatusNotFound)
	case err != nil:
		http.Error(w, "get audit event failed", http.StatusInternalServerError)
	default:
		result.ChangeDescription = changeDescription(result)
		httpx.OkJsonCtx(r.Context(), w, result)
	}
}

func parseID(raw string) (int64, error) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != raw {
		return 0, errors.New("invalid eventId")
	}
	return id, nil
}

func parseFilter(q url.Values) (Filter, error) {
	filter := Filter{Page: 1, Size: 20, ActorID: q.Get("actorId"), TargetID: q.Get("targetId"), Status: q.Get("status"), TraceID: q.Get("traceId")}
	filter.Realm, filter.EventType = q.Get("realm"), q.Get("eventType")
	filter.Account, filter.ClientIP, filter.UDID = q.Get("account"), q.Get("clientIp"), q.Get("udid")
	if filter.Account != "" {
		if filter.EventType != "" && filter.EventType != "LOGIN" {
			return Filter{}, errors.New("account requires LOGIN events")
		}
		filter.EventType = "LOGIN"
	}
	if filter.ClientIP != "" {
		addr, err := netip.ParseAddr(filter.ClientIP)
		if err != nil || addr.Zone() != "" {
			return Filter{}, errors.New("invalid clientIp")
		}
		filter.ClientIP = addr.Unmap().String()
	}
	filter.MenuCode, filter.ModuleCode, filter.ActionKey = q.Get("menuCode"), q.Get("moduleCode"), q.Get("actionKey")
	if filter.Realm != "" && filter.Realm != "PLATFORM" && filter.Realm != "OPERATOR" && filter.Realm != "AGENT" && filter.Realm != "MEMBER" {
		return Filter{}, errors.New("invalid realm")
	}
	if filter.EventType != "" && filter.EventType != "OPERATION" && filter.EventType != "LOGIN" && filter.EventType != "BEHAVIOR" {
		return Filter{}, errors.New("invalid eventType")
	}
	for _, code := range []string{filter.MenuCode, filter.ModuleCode, filter.ActionKey} {
		if code != "" && !sitePattern.MatchString(code) {
			return Filter{}, errors.New("invalid menuCode, moduleCode or actionKey")
		}
	}
	var err error
	if raw := q.Get("from"); raw != "" {
		filter.From, err = time.Parse(time.RFC3339Nano, raw)
		if err != nil || filter.From.UTC().Year() < 1 || filter.From.UTC().Year() > 9999 || filter.From.Nanosecond()%1_000_000 != 0 {
			return Filter{}, errors.New("invalid from timestamp")
		}
	}
	if raw := q.Get("to"); raw != "" {
		filter.To, err = time.Parse(time.RFC3339Nano, raw)
		if err != nil || filter.To.UTC().Year() < 1 || filter.To.UTC().Year() > 9999 || filter.To.Nanosecond()%1_000_000 != 0 {
			return Filter{}, errors.New("invalid to timestamp")
		}
	}
	if !filter.From.IsZero() && !filter.To.IsZero() && !filter.From.Before(filter.To) {
		return Filter{}, errors.New("from must precede to")
	}
	if raw := q.Get("catalogId"); raw != "" {
		filter.CatalogID, err = parseID(raw)
		if err != nil {
			return Filter{}, errors.New("invalid catalogId")
		}
	}
	if raw := q.Get("eventId"); raw != "" {
		filter.EventID, err = parseID(raw)
		if err != nil {
			return Filter{}, err
		}
	}
	if filter.TraceID != "" {
		id, err := trace.TraceIDFromHex(filter.TraceID)
		if err != nil {
			return Filter{}, errors.New("invalid traceId")
		}
		filter.TraceID = id.String()
	}
	if filter.Status != "" && filter.Status != "SUCCESS" && filter.Status != "FAILED" && filter.Status != "UNKNOWN" {
		return Filter{}, errors.New("invalid status")
	}
	if len(filter.ActorID) > 128 || len(filter.TargetID) > 128 {
		return Filter{}, errors.New("invalid actorId or targetId")
	}
	for _, value := range []struct {
		key string
		dst *int
		max int
	}{{"page", &filter.Page, 10000}, {"pageSize", &filter.Size, 100}} {
		if raw := q.Get(value.key); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > value.max {
				return Filter{}, errors.New("invalid " + value.key)
			}
			*value.dst = n
		}
	}
	return filter, nil
}
