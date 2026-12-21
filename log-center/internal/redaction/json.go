package redaction

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode"
)

// Match bearer credentials even when they occur in a free-text value.
var bearerCredential = regexp.MustCompile(`(?i)\bbearer[[:space:]]+[a-z0-9._~+/-]+=*`)

func JSON(input json.RawMessage, envelope, mask bool) (json.RawMessage, error) {
	if len(input) == 0 {
		return nil, nil
	}
	if !json.Valid(input) {
		// JSON parser errors can contain pieces of the original input.
		return nil, errors.New("invalid JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(input))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, errors.New("invalid JSON")
	}

	cleaned, err := json.Marshal(filterValue(value, envelope, false, mask))
	if err != nil {
		return nil, err
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, cleaned); err != nil {
		return nil, err
	}
	return compact.Bytes(), nil
}

func filterValue(value any, envelope, audit, mask bool) any {
	switch value := value.(type) {
	case map[string]any:
		for key, child := range value {
			if bearerCredential.MatchString(key) {
				delete(value, key)
				continue
			}
			if excludedField(key) && !(audit && (key == "userAgent" || key == "sessionId")) {
				if mask {
					value[key] = "***"
				} else {
					delete(value, key)
				}
				continue
			}
			if audit && (key == "userAgent" || key == "sessionId") {
				if _, ok := child.(string); !ok {
					delete(value, key)
					continue
				}
			}
			value[key] = filterValue(child, false, envelope && key == "audit", mask)
		}
	case []any:
		for i, child := range value {
			value[i] = filterValue(child, false, false, mask)
		}
	case string:
		return bearerCredential.ReplaceAllString(value, "Bearer [REDACTED]")
	}
	return value
}

func excludedField(key string) bool {
	key = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, key)
	switch key {
	case "auth", "bearer", "passwd", "pwd", "passphrase", "apikey",
		"clientsecret", "privatekey", "secret", "credentials", "sessionid",
		"request", "response", "httprequest", "httpresponse", "rawrequest", "rawresponse",
		"fullrequest", "fullresponse":
		return true
	}
	for _, suffix := range []string{
		"authorization", "cookie", "cookies", "token", "tokens", "password", "passwordhash", "salt",
		"useragent", "fingerprint", "requestbody", "responsebody",
		"requestheaders", "responseheaders", "requestpayload", "responsepayload",
	} {
		if strings.HasSuffix(key, suffix) {
			return true
		}
	}
	return false
}
