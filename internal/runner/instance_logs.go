package runner

import (
	"context"
	"fmt"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/logstore"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// LogReader is the slice of the log store the instance's own logs are read through (ADR 0155).
type LogReader interface {
	Read(ctx context.Context, q logstore.Query) (logstore.Page, error)
}

// WithLogs attaches the reader of the instance's logs; unset, a read is refused as an instance that keeps none.
func (s *Service) WithLogs(r LogReader) *Service {
	s.logs = r
	return s
}

// InstanceLogs reads the instance's own logs for logs:read, newest first.
func (s *Service) InstanceLogs(ctx context.Context, p logstore.Params) (logstore.Page, error) {
	if err := s.require(ctx, permissions.LogsRead); err != nil {
		return logstore.Page{}, err
	}
	q, err := p.Query(s.now())
	if err != nil {
		return logstore.Page{}, err
	}
	if s.logs == nil {
		return logstore.Page{}, fmt.Errorf("%w: this instance keeps no logs", apperrs.ErrInvalid)
	}
	return s.logs.Read(ctx, q)
}

// WithSSO attaches the read of the single sign-on settings instance_get includes, so runner never imports ee.
func (s *Service) WithSSO(read func(context.Context) (any, error)) *Service {
	s.sso = read
	return s
}

// WithSAML attaches the read of the SAML provider settings instance_get includes, so runner never imports ee.
func (s *Service) WithSAML(read func(context.Context) (any, error)) *Service {
	s.saml = read
	return s
}

// WithBranding attaches the read of the instance branding instance_get includes, so runner never imports ee.
func (s *Service) WithBranding(read func(context.Context) (any, error)) *Service {
	s.branding = read
	return s
}

// WithAudit attaches the read of the audit log settings instance_get includes, so runner never imports ee.
func (s *Service) WithAudit(read func(context.Context) (any, error)) *Service {
	s.audit = read
	return s
}

// WithEmail attaches the read of the instance's mail settings instance_get includes; a nil answer leaves it out.
func (s *Service) WithEmail(read func(context.Context) (any, error)) *Service {
	s.email = read
	return s
}

// WithOldRunMasking attaches the read of how far the masking of old runs is, which the upgrade status includes.
func (s *Service) WithOldRunMasking(read func(context.Context) (*OldRunMasking, error)) *Service {
	s.oldRunMasking = read
	return s
}

// WithStylingGuide attaches the guide instance_get returns for writing branding css, so runner never imports ee.
func (s *Service) WithStylingGuide(guide string) *Service {
	s.stylingGuide = guide
	return s
}

// WithBackups attaches the read of the backup settings and newest backups instance_get includes.
func (s *Service) WithBackups(read func(context.Context) (any, error)) *Service {
	s.backups = read
	return s
}

// WithSearchIndex attaches the read of the search by meaning setting instance_get includes; a nil answer leaves it out.
func (s *Service) WithSearchIndex(read func(context.Context) (any, error)) *Service {
	s.searchIndex = read
	return s
}

// WithLicense attaches the read of the enterprise license instance_get includes, so runner never imports ee.
func (s *Service) WithLicense(read func(context.Context) (any, error)) *Service {
	s.license = read
	return s
}
