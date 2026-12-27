package influence

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"
	_ "time/tzdata"
)

const nbuExchangeURL = "https://bank.gov.ua/NBUStatService/v1/statdirectory/exchange"

// time/tzdata above supplies this zone even in a minimal deployment.
var kyivTime, _ = time.LoadLocation("Europe/Kyiv")

func fetchNBURates(ctx context.Context, client *http.Client, endpoint string, day time.Time) (settingsPatch, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?date="+day.Format("20060102")+"&json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("NBU status %d", resp.StatusCode)
	}
	var rows []struct {
		CC           string
		Rate         float64
		ExchangeDate string
	}
	if err = json.NewDecoder(resp.Body).Decode(&rows); err != nil {
		return nil, err
	}
	rates := map[string]float64{"UAH": 1}
	rateDate := ""
	for _, row := range rows {
		if !KnownCurrency(row.CC) || row.CC == "UAH" {
			continue
		}
		effective, err := time.Parse("02.01.2006", row.ExchangeDate)
		date := effective.Format(time.DateOnly)
		if err != nil || date > day.Format(time.DateOnly) || (rateDate != "" && date != rateDate) || row.Rate <= 0 {
			return nil, fmt.Errorf("invalid NBU rate for %s", row.CC)
		}
		rateDate = date
		rates[row.CC] = row.Rate
	}
	if len(rates) != len(Currencies) {
		return nil, fmt.Errorf("incomplete NBU rates")
	}
	values, _ := json.Marshal(rates)
	date, _ := json.Marshal(rateDate)
	return settingsPatch{"rates": values, "ratesDate": date}, nil
}

// RunNBURates takes the National Bank's rates every day at nine, Kyiv time, or
// at start-up when that hour has passed unread; a failed read is tried again
// in an hour.
func (r *Repo) RunNBURates(ctx context.Context) {
	client := &http.Client{Timeout: 12 * time.Second}
	for ctx.Err() == nil {
		now := time.Now().In(kyivTime)
		target := time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, kyivTime)
		if !now.Before(target) {
			day := now.Format(time.DateOnly)
			cur, err := r.currentSettings(ctx)
			if err == nil && cur.SyncDay < day {
				var patch settingsPatch
				patch, err = fetchNBURates(ctx, client, nbuExchangeURL, now)
				if err == nil {
					_, _, err = r.changeSettings(ctx, patch, "NBU", day, true)
				}
			}
			target = target.AddDate(0, 0, 1)
			if err != nil {
				slog.Warn("influence.nbu_sync", "err", err)
				target = now.Add(time.Hour)
			}
		}
		timer := time.NewTimer(time.Until(target))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
