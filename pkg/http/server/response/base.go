package response

import "net/http"

type Base struct {
	Code    int    `json:"-"`
	Message string `json:"-"`
}

func (r Base) HTTPStatusCode() int {
	if http.StatusText(r.Code) != "" {
		return r.Code
	}
	return http.StatusOK
}

func (r Base) HTTPResponseMessage() string {
	return r.Message
}

func HasHTTPStatusCode(res any) (int, bool) {
	if statuser, ok := res.(interface{ HTTPStatusCode() int }); ok {
		return statuser.HTTPStatusCode(), true
	}

	return 0, false
}

func HasHTTPResponseMessage(res any) (string, bool) {
	if msger, ok := res.(interface{ HTTPResponseMessage() string }); ok {
		msg := msger.HTTPResponseMessage()
		return msg, msg != ""
	}

	return "", false
}
