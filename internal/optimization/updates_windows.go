package optimization

import (
	"fmt"
	"time"
)

const (
	updateUX      = `SOFTWARE\Microsoft\WindowsUpdate\UX\Settings`
	updatePolicy  = `SOFTWARE\Policies\Microsoft\Windows\WindowsUpdate`
	pauseLimit    = "FlightSettingsMaxPauseDays"
	savedLimit    = "PreviousMaxPauseDays"
	extendedLimit = uint32(7000)
)

var pauseDates = []struct{ start, end string }{
	{"PauseFeatureUpdatesStartTime", "PauseFeatureUpdatesEndTime"},
	{"PauseQualityUpdatesStartTime", "PauseQualityUpdatesEndTime"},
	{"PauseUpdatesStartTime", "PauseUpdatesExpiryTime"},
}

func pauseUntil(loc *time.Location) time.Time { return time.Date(2042, 1, 1, 0, 0, 0, 0, loc) }

func updateStatus(s store, now time.Time) Setting {
	item := Setting{ID: "updates", Mode: "unknown", Detail: "无法读取暂停日期，请检查 Windows 更新设置。"}
	// Do not override organization policies or silently report a successful resume.
	for _, policy := range []struct{ path, name string }{
		{updatePolicy + `\AU`, "NoAutoUpdate"},
		{updatePolicy, "SetDisablePauseUXAccess"},
	} {
		value, err := number(s, policy.path, policy.name, 0)
		if err != nil {
			return item
		}
		if value != 0 {
			return Setting{ID: item.ID, Mode: "restricted", Detail: "系统策略限制了自动更新或暂停操作，请检查 Windows 更新设置。"}
		}
	}
	var latest time.Time
	for _, pair := range pauseDates {
		v, err := s.read(updateUX, pair.end)
		if err != nil {
			return item
		}
		if v == nil || v == "" {
			continue
		}
		text, ok := v.(string)
		if !ok {
			return item
		}
		when, err := time.Parse(time.RFC3339, text)
		if err != nil {
			return item
		}
		if when.After(latest) {
			latest = when
		}
	}
	if latest.After(now) {
		return Setting{ID: item.ID, Mode: "off", Detail: "暂停至 " + latest.In(now.Location()).Format("2006 年 1 月 2 日") + "，打开开关即可恢复更新。"}
	}
	return Setting{ID: item.ID, Mode: "on"}
}

// Change the Settings pause dates only. Leave services and AU policies alone.
func setUpdates(s store, enabled bool, now time.Time) error {
	var changes []edit
	limit, err := number(s, updateUX, pauseLimit, 0)
	if err != nil {
		return err
	}
	var start, end any
	if !enabled {
		target := pauseUntil(now.Location())
		if !now.Before(target) {
			return fmt.Errorf("暂停截止日期已过")
		}
		start = now.UTC().Format(time.RFC3339)
		end = target.Format(time.RFC3339)
		days := uint32((target.Sub(now) + 24*time.Hour - 1) / (24 * time.Hour))
		if limit < days {
			// Keep an existing higher cap. A missing value is restored by deletion.
			previous, err := s.read(updateUX, pauseLimit)
			if err != nil {
				return err
			}
			changes = append(changes, edit{preferences, savedLimit, previous}, edit{preferences, "PauseLimitExtended", max(days, extendedLimit)}, edit{updateUX, pauseLimit, max(days, extendedLimit)})
		}
	}
	for _, pair := range pauseDates {
		changes = append(changes, edit{updateUX, pair.start, start}, edit{updateUX, pair.end, end})
	}
	if enabled {
		extended, err := number(s, preferences, "PauseLimitExtended", 0)
		if err != nil {
			return err
		}
		if extended > 0 {
			if limit == extended {
				prev, err := s.read(preferences, savedLimit)
				if err != nil {
					return err
				}
				if prev != nil {
					if _, ok := prev.(uint32); !ok {
						return fmt.Errorf("保存的暂停上限无效")
					}
				}
				changes = append(changes, edit{updateUX, pauseLimit, prev})
			}
			changes = append(changes, edit{preferences, savedLimit, nil}, edit{preferences, "PauseLimitExtended", nil})
		}
	}
	return apply(s, changes...)
}
