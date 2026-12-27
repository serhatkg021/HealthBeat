package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"healthbeat-server/internal/model"
	"healthbeat-server/internal/store"
)

func (d *Deps) handleListThresholds(w http.ResponseWriter, r *http.Request) error {
	fail := failWith("eşikler listelenemedi")
	scope := d.scope(r)

	if scope.IsSuperAdmin() {
		thresholds, err := d.thresholds.List(r.Context())
		if err != nil {
			return fail("list thresholds", err)
		}
		writeJSON(w, http.StatusOK, thresholds)
		return nil
	}

	// Kendi dalının eşiklerine ek olarak üst zincirin eşikleri de (salt okunur bağlam) döner: sunucuya uygulanan geçerli
	// değer üst şirketten miras alınmış olabilir ve yönetici bunu görmeden neyin uygulandığını bilemez. Düzenleme/silme
	// yine yalnızca kendi dalı içindir (access.Scope.CanManageThreshold).
	orgIDs, err := scope.ManagedOrgIDs(r.Context())
	if err == nil {
		var contextIDs []uuid.UUID
		if contextIDs, err = scope.ContextOrgIDs(r.Context()); err == nil {
			orgIDs = append(orgIDs, contextIDs...)
		}
	}
	if err != nil {
		return fail("list thresholds: list user organizations", err)
	}
	thresholds, err := d.thresholds.ListForOrganizations(r.Context(), orgIDs)
	if err != nil {
		return fail("list thresholds", err)
	}
	writeJSON(w, http.StatusOK, thresholds)
	return nil
}

type thresholdRequest struct {
	// OrganizationID boşsa genel varsayılan (yalnızca super_admin), doluysa o organizasyonun (ve altındaki dalın)
	// varsayılanıdır.
	OrganizationID *uuid.UUID `json:"organization_id"`
	MetricType     string     `json:"metric_type"`
	WarningLevel   float64    `json:"warning_level"`
	CriticalLevel  float64    `json:"critical_level"`
	// DurationSeconds: eşik kesintisiz bu kadar saniye aşılınca alert açılır; boş = hemen (bkz. model.DurationMetricTypes).
	DurationSeconds *int `json:"duration_seconds"`
	// Off true ise metrik bu organizasyonda (ve altındaki dalda) kapatılır, üst kapsamda tanımlı olsa da; seviye verilmez.
	Off bool `json:"off"`
}

// errSystemThresholdOff: genel kapsamın üstünde kapatılacak bir şey yoktur; orada eşiği silmek aynı sonucu verir.
var errSystemThresholdOff = errors.New("sistem kapsamında eşik kapatılmaz; eşiği silin")

func (req *thresholdRequest) Validate() error {
	if !model.ValidThresholdMetricType(req.MetricType) {
		return errors.New("metric_type " + strings.Join(model.ThresholdMetricTypes, ", ") + " değerlerinden biri olmalı")
	}
	if req.Off {
		switch {
		case req.OrganizationID == nil:
			return errSystemThresholdOff
		case req.WarningLevel != 0 || req.CriticalLevel != 0 || req.DurationSeconds != nil:
			return errors.New("off ile seviye ya da süre verilmez")
		}
		return nil
	}
	if err := model.ValidateThresholdLevels(req.MetricType, req.WarningLevel, req.CriticalLevel); err != nil {
		return err
	}
	return model.ValidateThresholdDuration(req.MetricType, req.DurationSeconds)
}

func (d *Deps) handleCreateThreshold(w http.ResponseWriter, r *http.Request) error {
	fail := failWith("eşik oluşturulamadı")
	req, err := bind[thresholdRequest](r)
	if err != nil {
		return err
	}
	allowed, err := d.scope(r).CanManageThreshold(r.Context(), req.OrganizationID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return notFound("organizasyon bulunamadı")
	case err != nil:
		return fail("create threshold: check access", err)
	case !allowed:
		return forbidden()
	}

	threshold, err := d.thresholds.Create(r.Context(), store.CreateThresholdParams{
		OrganizationID: req.OrganizationID,
		MetricType:     req.MetricType,
		WarningLevel:   req.WarningLevel,
		CriticalLevel:  req.CriticalLevel,

		DurationSeconds: req.DurationSeconds,
		Off:             req.Off,
	})
	if err != nil {
		return storeError(err, "organizasyon bulunamadı", fail, "create threshold")
	}

	targetID := threshold.ID.String()
	d.logAudit(r, "threshold.create", "threshold", &targetID, map[string]any{
		"metric_type":      threshold.MetricType,
		"warning_level":    threshold.WarningLevel,
		"critical_level":   threshold.CriticalLevel,
		"duration_seconds": threshold.DurationSeconds,
		"off":              threshold.Off,
	})
	writeJSON(w, http.StatusCreated, threshold)
	return nil
}

func (d *Deps) handleGetThreshold(w http.ResponseWriter, r *http.Request) error {
	fail := failWith("eşik alınamadı")
	id, err := pathID(r, "geçersiz eşik kimliği")
	if err != nil {
		return err
	}

	threshold, err := d.thresholds.GetByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("eşik bulunamadı")
	}
	if err != nil {
		return fail("get threshold", err)
	}

	allowed, err := d.scope(r).CanManageThreshold(r.Context(), threshold.OrganizationID)
	if err != nil {
		return fail("get threshold: check access", err)
	}
	if !allowed {
		return forbidden()
	}

	writeJSON(w, http.StatusOK, threshold)
	return nil
}

// managedThreshold, id'li varsayılan eşiği yükler ve çağıranın onu düzenleyebildiğini denetler (bkz.
// access.Scope.CanManageThreshold). Beklenmeyen hatalar fail ile op öneki taşıyarak loglanır.
func (d *Deps) managedThreshold(r *http.Request, id uuid.UUID, op string, fail failFunc) (model.ThresholdConfig, error) {
	threshold, err := d.thresholds.GetByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return model.ThresholdConfig{}, notFound("eşik bulunamadı")
	}
	if err != nil {
		return model.ThresholdConfig{}, fail(op+": lookup", err)
	}
	allowed, err := d.scope(r).CanManageThreshold(r.Context(), threshold.OrganizationID)
	if err != nil {
		return model.ThresholdConfig{}, fail(op+": check access", err)
	}
	if !allowed {
		return model.ThresholdConfig{}, forbidden()
	}
	return threshold, nil
}

type updateThresholdRequest struct {
	WarningLevel  *float64 `json:"warning_level"`
	CriticalLevel *float64 `json:"critical_level"`
	// DurationSeconds: verilmemiş = değişmez; null = kaldır (hemen); sayı = süre.
	DurationSeconds json.RawMessage `json:"duration_seconds"`
	// Off true eşiği bu organizasyonda kapatır (başka alan verilmez). Kapalı bir eşik iki seviye birlikte verilerek açılır.
	Off bool `json:"off"`
}

// patch, isteği var olan eşiğe göre doğrular ve store değişikliğine çevirir.
func (req updateThresholdRequest) patch(existing model.ThresholdConfig) (store.ThresholdPatch, error) {
	setDuration, duration, err := req.duration()
	if err != nil {
		return store.ThresholdPatch{}, err
	}
	if req.Off {
		switch {
		case existing.OrganizationID == nil:
			return store.ThresholdPatch{}, errSystemThresholdOff
		case req.WarningLevel != nil || req.CriticalLevel != nil || setDuration:
			return store.ThresholdPatch{}, errors.New("off ile seviye ya da süre verilmez")
		}
		off, zero := true, 0.0
		return store.ThresholdPatch{WarningLevel: &zero, CriticalLevel: &zero, SetDuration: true, Off: &off}, nil
	}
	p := store.ThresholdPatch{WarningLevel: req.WarningLevel, CriticalLevel: req.CriticalLevel, SetDuration: setDuration, Duration: duration}
	if existing.Off {
		if req.WarningLevel == nil || req.CriticalLevel == nil {
			return store.ThresholdPatch{}, errors.New("kapalı eşiği açmak için warning_level ve critical_level birlikte verilmeli")
		}
		off := false
		p.Off = &off
	}
	// Seviyeleri GÜNCELLEMEDEN SONRAKİ hâlleriyle doğrula, ama yalnızca istek onları değiştiriyorsa:
	// ilgisiz bir düzenleme eski verilerde başarısız olmamalı.
	if req.WarningLevel != nil || req.CriticalLevel != nil {
		warning, critical := existing.WarningLevel, existing.CriticalLevel
		if req.WarningLevel != nil {
			warning = *req.WarningLevel
		}
		if req.CriticalLevel != nil {
			critical = *req.CriticalLevel
		}
		if err := model.ValidateThresholdLevels(existing.MetricType, warning, critical); err != nil {
			return store.ThresholdPatch{}, err
		}
	}
	return p, model.ValidateThresholdDuration(existing.MetricType, duration)
}

// duration, DurationSeconds'ı çözer: set false ise alan verilmemiştir.
func (req updateThresholdRequest) duration() (set bool, d *int, err error) {
	if len(req.DurationSeconds) == 0 {
		return false, nil, nil
	}
	if string(req.DurationSeconds) == "null" {
		return true, nil, nil
	}
	var n int
	if err := json.Unmarshal(req.DurationSeconds, &n); err != nil {
		return false, nil, errors.New("duration_seconds bir tam sayı ya da null olmalı")
	}
	return true, &n, nil
}

func (d *Deps) handleUpdateThreshold(w http.ResponseWriter, r *http.Request) error {
	fail := failWith("eşik güncellenemedi")
	id, err := pathID(r, "geçersiz eşik kimliği")
	if err != nil {
		return err
	}
	existing, err := d.managedThreshold(r, id, "update threshold", fail)
	if err != nil {
		return err
	}

	req, err := bind[updateThresholdRequest](r)
	if err != nil {
		return err
	}
	patch, err := req.patch(existing)
	if err != nil {
		return badRequest(err.Error())
	}

	threshold, err := d.thresholds.Update(r.Context(), id, patch)
	if err != nil {
		return storeError(err, "eşik bulunamadı", fail, "update threshold")
	}

	targetID := threshold.ID.String()
	d.logAudit(r, "threshold.update", "threshold", &targetID, map[string]any{
		"warning_level":    threshold.WarningLevel,
		"critical_level":   threshold.CriticalLevel,
		"duration_seconds": threshold.DurationSeconds,
		"off":              threshold.Off,
	})
	writeJSON(w, http.StatusOK, threshold)
	return nil
}

func (d *Deps) handleDeleteThreshold(w http.ResponseWriter, r *http.Request) error {
	fail := failWith("eşik silinemedi")
	id, err := pathID(r, "geçersiz eşik kimliği")
	if err != nil {
		return err
	}
	if _, err := d.managedThreshold(r, id, "delete threshold", fail); err != nil {
		return err
	}

	err = d.thresholds.Delete(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("eşik bulunamadı")
	}
	if err != nil {
		return fail("delete threshold", err)
	}

	targetID := id.String()
	d.logAudit(r, "threshold.delete", "threshold", &targetID, nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
