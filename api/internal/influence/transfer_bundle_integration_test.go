package influence

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
)

// postTransfer sends a preview or a commit the way the screen does.
func postTransfer(t *testing.T, h http.HandlerFunc, entity string, files map[string]string) TransferPlan {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("entity", entity); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		part, err := form.CreateFormFile(name, name+".csv")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	rec := httptest.NewRecorder()
	h(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", entity, rec.Code, rec.Body)
	}
	var plan TransferPlan
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	return plan
}

// On an empty database the preview of a whole export promises what the
// commit, section by section, then does.
func TestTransferWholeExportPreviewMatchesCommit(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	const (
		bloggers  = "Instagram,Країна\nolena,PL\n"
		countries = "Код,Фокус\nPL,так\n"
		partners  = "ID партнера,Країна,Партнер\np1,PL,Anna\np2,DE,Berta\n"
	)
	ads := adPackageCSV + "nobody,mvpZ,2026-09,15.09.2026,1000,,\n"

	alone := postTransfer(t, h.TransferPreview, "ads", map[string]string{"file": ads})
	if alone.Create != 0 || alone.Skipped != 4 {
		t.Errorf("ads on their own: %+v", alone)
	}
	adsPreview := postTransfer(t, h.TransferPreview, "ads", map[string]string{"file": ads, "bloggers": bloggers})
	partnersPreview := postTransfer(t, h.TransferPreview, "countryPartners", map[string]string{"file": partners, "countries": countries})
	if n, err := h.repo.ListBloggers(context.Background(), BloggerQuery{Limit: 10}); err != nil || len(n) != 0 {
		t.Fatalf("a preview stored bloggers: %v %v", n, err)
	}

	postTransfer(t, h.TransferCommit, "bloggers", map[string]string{"file": bloggers})
	postTransfer(t, h.TransferCommit, "countries", map[string]string{"file": countries})
	adsCommit := postTransfer(t, h.TransferCommit, "ads", map[string]string{"file": ads})
	partnersCommit := postTransfer(t, h.TransferCommit, "countryPartners", map[string]string{"file": partners})

	if adsPreview.Create != 3 || adsPreview.Skipped != 1 || adsCommit.Create != 3 || adsCommit.Skipped != 1 || adsCommit.Applied != 3 {
		t.Errorf("ads: preview %+v, commit %+v", adsPreview, adsCommit)
	}
	if partnersPreview.Create != 1 || partnersPreview.Skipped != 1 || partnersCommit.Create != 1 || partnersCommit.Skipped != 1 {
		t.Errorf("partners: preview %+v, commit %+v", partnersPreview, partnersCommit)
	}
}

// Two bloggers of one file with the same code stay two people; a code whose
// holder the file no longer has is a renamed account.
func TestTransferBloggersSharingAPromoCode(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	file := []byte("Instagram,Ім'я,Промокод\nolena,Olena,PROMO10\nmaria,Maria,PROMO10\n")
	for _, apply := range []bool{false, true} {
		plan, err := h.planBloggers(ctx, file, apply)
		if err != nil {
			t.Fatal(err)
		}
		if plan.Create != 1 || plan.Skipped != 1 || plan.Update != 0 {
			t.Errorf("apply %v: %+v", apply, plan)
		}
	}
	stored, err := h.repo.ListBloggers(ctx, BloggerQuery{Limit: 10})
	if err != nil || len(stored) != 1 || stored[0].Name != "Olena" {
		t.Fatalf("stored: %+v %v", stored, err)
	}
	renamed, err := h.planBloggers(ctx, []byte("Instagram,Ім'я,Промокод\nolena.new,Olena K,PROMO10\n"), false)
	if err != nil || renamed.Update != 1 {
		t.Errorf("renamed: %+v %v", renamed, err)
	}
}

func TestTransferPlanTrimKeepsSkippedRows(t *testing.T) {
	var plan TransferPlan
	for i := range 5 {
		plan.add(TransferRow{Line: i + 2, Action: ActionCreate})
	}
	plan.add(TransferRow{Line: 7, Action: ActionSkip})
	plan.trim(2)
	if len(plan.Rows) != 2 || plan.Rows[0].Line != 7 || plan.Rows[1].Line != 2 {
		t.Errorf("rows: %+v", plan.Rows)
	}
}
