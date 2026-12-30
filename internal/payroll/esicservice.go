package payroll

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/documents"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

var (
	ErrMatchESIC      = errors.New("payroll: confirm which column of the uploaded ESIC template is which first")
	ErrNoESICTemplate = errors.New("payroll: no ESIC template is uploaded")
)

// UseDocuments gives the service the uploaded documents, where the ESIC template is kept.
func (s *Service) UseDocuments(d *documents.Service) *Service {
	s.docs = d
	return s
}

// TemplateView is the uploaded ESIC template and the matching of its columns.
type TemplateView struct {
	FileName    string      `json:"fileName"` // "" when none is uploaded
	UploadedAt  *time.Time  `json:"uploadedAt"`
	Headers     []string    `json:"headers"`
	Fingerprint string      `json:"fingerprint"`
	Suggested   []string    `json:"suggested"`
	Confirmed   []string    `json:"confirmed"` // nil: not confirmed for these headers
	ConfirmedBy string      `json:"confirmedBy"`
	ConfirmedAt *time.Time  `json:"confirmedAt"`
	Fields      []ESICField `json:"fields"`
}

func (s *Service) template(ctx context.Context, u auth.User, companyID int64) (TemplateView, Template, []byte, error) {
	q := dbgen.New(s.pool)
	ok, err := q.CompanyInFirm(ctx, dbgen.CompanyInFirmParams{ID: companyID, FirmID: u.FirmID})
	if err != nil {
		return TemplateView{}, Template{}, nil, err
	}
	if !ok {
		return TemplateView{}, Template{}, nil, companies.ErrNotFound
	}
	v := TemplateView{Fields: ESICFields, Headers: []string{}, Suggested: []string{}}
	doc, err := q.CurrentCompanyDocument(ctx, dbgen.CurrentCompanyDocumentParams{CompanyID: companyID, FirmID: u.FirmID, DocumentCode: "ESIC_TEMPLATE"})
	if errors.Is(err, pgx.ErrNoRows) || s.docs == nil {
		return v, Template{}, nil, nil
	}
	if err != nil {
		return TemplateView{}, Template{}, nil, err
	}
	_, rc, err := s.docs.Open(ctx, u, companyID, doc.ID)
	if err != nil {
		return TemplateView{}, Template{}, nil, err
	}
	data, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		return TemplateView{}, Template{}, nil, err
	}
	t, err := ReadTemplate(data)
	if err != nil {
		return TemplateView{}, Template{}, nil, err
	}
	at := doc.UploadedAt.Time
	v.FileName, v.UploadedAt, v.Headers, v.Fingerprint, v.Suggested = doc.OriginalName, &at, t.Headers, t.Fingerprint, t.Suggest()
	m, err := q.LatestESICMapping(ctx, dbgen.LatestESICMappingParams{CompanyID: companyID, Fingerprint: t.Fingerprint})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return TemplateView{}, Template{}, nil, err
	default:
		if err := json.Unmarshal(m.Fields, &v.Confirmed); err != nil {
			return TemplateView{}, Template{}, nil, err
		}
		ca := m.ConfirmedAt.Time
		v.ConfirmedBy, v.ConfirmedAt = m.ConfirmedByName, &ca
	}
	return v, t, data, nil
}

// ESICTemplate shows the uploaded ESIC template's columns and how they are matched.
func (s *Service) ESICTemplate(ctx context.Context, u auth.User, companyID int64) (TemplateView, error) {
	v, _, _, err := s.template(ctx, u, companyID)
	return v, err
}

// ConfirmESICMatch records which of our fields goes in each column of the uploaded template (any
// role, as with uploads). fingerprint must be the current template's, so a changed template is
// matched again.
func (s *Service) ConfirmESICMatch(ctx context.Context, u auth.User, companyID int64, fingerprint string, fields []string) (TemplateView, error) {
	v, t, _, err := s.template(ctx, u, companyID)
	if err != nil {
		return TemplateView{}, err
	}
	if v.FileName == "" {
		return TemplateView{}, ErrNoESICTemplate
	}
	if fingerprint != t.Fingerprint {
		return TemplateView{}, documents.ValidationError{"fields": "The template was replaced: check the matching again."}
	}
	if msg := t.CheckFields(fields); msg != "" {
		return TemplateView{}, documents.ValidationError{"fields": msg}
	}
	headers, _ := json.Marshal(t.Headers)
	fieldsJSON, _ := json.Marshal(fields)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := dbgen.New(tx).SaveESICMapping(ctx, dbgen.SaveESICMappingParams{FirmID: u.FirmID, CompanyID: companyID,
			Fingerprint: t.Fingerprint, Headers: headers, Fields: fieldsJSON, ConfirmedBy: u.ID}); err != nil {
			return err
		}
		var old any
		if v.Confirmed != nil {
			old = v.Confirmed
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "esic_template_match",
			EntityID: strconv.FormatInt(companyID, 10), Action: "confirm", Old: old, New: map[string]any{"headers": t.Headers, "fields": fields}})
	})
	if err != nil {
		return TemplateView{}, err
	}
	return s.ESICTemplate(ctx, u, companyID)
}
