// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package httpserver

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/antgroup/hugescm/pkg/serve"
	"github.com/antgroup/hugescm/pkg/serve/database"
)

type Request struct {
	*http.Request
	U *database.User
	N *database.Namespace
	R *database.Repository
}

func (r *Request) W(message string) string {
	return serve.W(r.Request, message)
}

func resolveScheme(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	for _, header := range []string{"X-Forwarded-Proto", "X-Real-Scheme", "X-Client-Scheme"} {
		value := strings.TrimSpace(r.Header.Get(header))
		if value == "" {
			continue
		}
		// A chain of proxies may append its own hop: "https,http".
		if i := strings.IndexByte(value, ','); i >= 0 {
			value = strings.TrimSpace(value[:i])
		}
		if value != "" {
			return value
		}
	}
	return "http"
}

func (r *Request) makeRemoteURL() string {
	return fmt.Sprintf("%s://%s/%s/%s", resolveScheme(r.Request), r.Host, r.N.Path, r.R.Path)
}
