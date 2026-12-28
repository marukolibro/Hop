package mcp

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"hop/internal/service"
)

func (s *Server) registerResources() {
	s.mcpServer.AddResource(&mcp.Resource{
		URI:         "hop://overview",
		Name:        "overview",
		Title:       "Hop Overview",
		Description: "Current Hop runtime overview snapshot (redacted).",
		MIMEType:    "application/json",
	}, s.readOverviewResource)

	s.mcpServer.AddResource(&mcp.Resource{
		URI:         "hop://custom-rules",
		Name:        "custom-rules",
		Title:       "Custom Rules",
		Description: "User custom routing rules in Hop's versioned JSON export format.",
		MIMEType:    "application/json",
	}, s.readCustomRulesResource)

	s.mcpServer.AddResource(&mcp.Resource{
		URI:         "hop://proxy-groups",
		Name:        "proxy-groups",
		Title:       "Proxy Groups",
		Description: "Policy groups, selected nodes, and region counts.",
		MIMEType:    "application/json",
	}, s.readProxyGroupsResource)

	s.mcpServer.AddResource(&mcp.Resource{
		URI:         "hop://config",
		Name:        "config",
		Title:       "Hop Config",
		Description: "Proxy port, exceptions, bypass list, redacted LAN state, and safe preferences.",
		MIMEType:    "application/json",
	}, s.readConfigResource)
}

func (s *Server) readOverviewResource(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	out, err := s.buildOverview(ctx)
	if err != nil {
		return nil, err
	}
	text, err := marshalResourceJSON(out)
	if err != nil {
		return nil, err
	}
	return jsonResourceResult(req.Params.URI, text), nil
}

func (s *Server) readCustomRulesResource(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	rules, err := s.deps.Rules.List()
	if err != nil {
		return nil, err
	}
	raw, err := service.ExportCustomRulesJSON(rules)
	if err != nil {
		return nil, err
	}
	return jsonResourceResult(req.Params.URI, string(raw)), nil
}

func (s *Server) readProxyGroupsResource(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	out, err := s.buildProxyGroups(ctx)
	if err != nil {
		return nil, err
	}
	text, err := marshalResourceJSON(out)
	if err != nil {
		return nil, err
	}
	return jsonResourceResult(req.Params.URI, text), nil
}

func (s *Server) readConfigResource(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	out, err := s.buildConfig(ctx)
	if err != nil {
		return nil, err
	}
	text, err := marshalResourceJSON(out)
	if err != nil {
		return nil, err
	}
	return jsonResourceResult(req.Params.URI, text), nil
}

func jsonResourceResult(uri string, text string) *mcp.ReadResourceResult {
	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{{
			URI:      uri,
			MIMEType: "application/json",
			Text:     text,
		}},
	}
}
