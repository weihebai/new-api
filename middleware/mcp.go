package middleware

import (
	"bytes"
	"crypto/subtle"
	"io"
	"net"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// PrivateMCPAuth only accepts the pinned, read-only PAT. Browser sessions and
// legacy dashboard tokens must never grant access to this endpoint.
func PrivateMCPAuth(cfg service.MCPConfig, proxy string) gin.HandlerFunc {
	trustedProxy := net.ParseIP(proxy)
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		host, _, _ := net.SplitHostPort(c.Request.RemoteAddr)
		peer := net.ParseIP(host)
		forwardedTLS := trustedProxy != nil && trustedProxy.Equal(peer) && c.GetHeader("X-Forwarded-Proto") == "https"
		if (c.Request.TLS == nil && !forwardedTLS && !peer.IsLoopback()) || len(c.Request.Header.Values("Origin")) != 0 || c.Request.URL.RawQuery != "" {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		fields := strings.Fields(c.GetHeader("Authorization"))
		if len(c.Request.Header.Values("Authorization")) != 1 || len(fields) != 2 ||
			!strings.EqualFold(fields[0], "Bearer") || !strings.HasPrefix(fields[1], model.AccessTokenPrefix) ||
			subtle.ConstantTimeCompare([]byte(model.AccessTokenFingerprint(fields[1])), []byte(cfg.Fingerprint)) != 1 {
			common.SysLog(common.LogText("MCP authentication rejected"))
			c.Header("WWW-Authenticate", `Bearer realm="mcp"`)
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		lookup := lookupAccessToken(c, fields[1])
		if lookup.user == nil || lookup.token == nil {
			common.SysLog(common.LogText("MCP authentication rejected"))
			c.Header("WWW-Authenticate", `Bearer realm="mcp"`)
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		entry := model.AuditLog{UserId: lookup.user.Id, Username: lookup.user.Username, ActorRole: lookup.user.Role,
			Category: model.AuditCategoryAccessToken, TokenRef: lookup.ref, AuthMethod: "access_token", Action: "mcp.request"}
		defer func() { model.RecordAuditLog(c, entry) }()
		if lookup.err != nil || lookup.token.ExpiresAt <= 0 {
			c.Header("WWW-Authenticate", `Bearer realm="mcp"`)
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		if !cfg.Allows(lookup.user.Id, lookup.user.Role, lookup.user.Status, lookup.token.GetScopes()) {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		if keys := c.Request.Header.Values("X-MCP-Probe-Key"); len(keys) > 0 {
			c.Request.Header.Del("X-MCP-Probe-Key")
			if len(keys) != 1 || len(keys[0]) != 64 || cfg.ProbeFingerprint == "" || subtle.ConstantTimeCompare([]byte(model.AccessTokenFingerprint(keys[0])), []byte(cfg.ProbeFingerprint)) != 1 {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
			c.Set("mcp_probe", true)
		}
		setAccessTokenContext(c, lookup)
		c.Request.Header.Del("Authorization")
		if c.Request.Method == http.MethodPost {
			body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10))
			if err != nil {
				c.AbortWithStatus(http.StatusRequestEntityTooLarge)
				return
			}
			c.Request.Body = io.NopCloser(bytes.NewReader(body))
			if gjson.GetBytes(body, "method").String() == "tools/call" {
				switch name := gjson.GetBytes(body, "params.name").String(); name {
				case "channel_status", "model_activity", "recent_errors", "user_activity", "daily_report", "probe_channel":
					entry.Action = "mcp." + name
					if name == "probe_channel" {
						setID := gjson.GetBytes(body, "params.arguments.channel_id").Int()
						entry.Other.Op = &model.AuditOperation{Action: entry.Action, Params: model.AuditFields{"channel_id": setID}}
					}
				}
			}
		}
		writer := &auditResponseWriter{ResponseWriter: c.Writer, body: bytes.NewBuffer(nil), maxSize: 64 << 10}
		c.Writer = writer
		c.Next()
		// JSON-RPC and tool errors can both be delivered with HTTP 200.
		entry.Success = writer.Status() < 400 && !gjson.GetBytes(writer.body.Bytes(), "error").Exists() &&
			!gjson.GetBytes(writer.body.Bytes(), "result.isError").Bool()
	}
}
