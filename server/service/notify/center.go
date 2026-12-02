package notify

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rehiy/libgo/logman"

	"isrvd/pkgs/cstore"
	"isrvd/server/config"
)

const (
	alertHistoryLimit = 500
	alertActiveLimit  = 500
	alertRecordLimit  = alertHistoryLimit + alertActiveLimit
	alertHistoryFile  = "events.json"
)

var (
	alertMu          sync.Mutex
	ErrAlertNotFound = errors.New("alert not found")
	ErrAlertAction   = errors.New("invalid alert action")
)

// AlertRecord 表示一次告警生命周期；状态仅反映最近一次已观测的事件。
type AlertRecord struct {
	ID             string        `json:"id"`
	Key            string        `json:"key"`
	Event          Event         `json:"event"`
	InitialEvent   Event         `json:"initialEvent"`
	State          string        `json:"state"`
	FirstSeen      int64         `json:"firstSeen"`
	UpdatedAt      int64         `json:"updatedAt"`
	Count          int           `json:"count"`
	AcknowledgedAt int64         `json:"acknowledgedAt"`
	AcknowledgedBy string        `json:"acknowledgedBy"`
	SilencedUntil  int64         `json:"silencedUntil"`
	Delivery       AlertDelivery `json:"delivery"`
	Revision       string        `json:"revision"`
}

// AlertDelivery 只记录最近一次事件的投递统计，不保存通知地址或密钥。
type AlertDelivery struct {
	Pending    int  `json:"pending"`
	Unknown    int  `json:"unknown,omitempty"` // 超过投递时限后仍未记录结果
	Succeeded  int  `json:"succeeded"`
	Failed     int  `json:"failed"`
	Skipped    int  `json:"skipped"`
	Suppressed bool `json:"suppressed"`
}

type alertDeliveryRef struct {
	root     string
	id       string
	revision string
}

func alertID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand.Read is guaranteed to succeed on supported Go versions.
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

func alertRoot() string {
	return filepath.Join(config.Current().Server.RootDirectory, "alerts")
}

// alertStore 在同一锁内完成读取和原子替换，配置重载不会丢失已提交记录。
func alertStore(root string, update func([]AlertRecord) ([]AlertRecord, error)) ([]AlertRecord, error) {
	alertMu.Lock()
	defer alertMu.Unlock()
	store, err := cstore.Open(root)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	data, err := store.Get(alertHistoryFile)
	if err != nil {
		return nil, err
	}
	rows := make([]AlertRecord, 0)
	if len(data) != 0 {
		if err := json.Unmarshal(data, &rows); err != nil {
			return nil, err // 损坏的存储不得被新事件覆盖。
		}
	}
	if update == nil {
		return rows, nil
	}
	rows, err = update(rows)
	if err != nil {
		return nil, err
	}
	rows = trimAlertRecords(rows)
	encoded, err := json.Marshal(rows)
	if err != nil {
		return nil, err
	}
	if err := store.CheckAndSet(alertHistoryFile, data, encoded); err != nil {
		return nil, err
	}
	return rows, nil
}

// trimAlertRecords 独立限制未恢复和历史记录，避免历史事件挤掉未恢复告警。
func trimAlertRecords(rows []AlertRecord) []AlertRecord {
	result := rows[:0]
	active, history := 0, 0
	for _, row := range rows {
		if row.State == "open" {
			if active >= alertActiveLimit {
				continue
			}
			active++
		} else {
			if history >= alertHistoryLimit {
				continue
			}
			history++
		}
		result = append(result, row)
	}
	return result
}

// recordAlert 将同一资源的连续告警合并，恢复后再次告警使用新的 ID。
func recordAlert(root, key string, event Event, deliveries int) (*alertDeliveryRef, bool, error) {
	revision := alertID()
	row := AlertRecord{
		ID: revision, Key: key, Event: event, State: "event",
		FirstSeen: event.Timestamp, UpdatedAt: event.Timestamp, Count: 1, Revision: revision,
	}
	recovering := strings.HasSuffix(event.Event, ".recover")
	if key != "" {
		row.State = "open"
		if recovering {
			row.State = "recovered"
		}
	}
	suppressed := false
	_, err := alertStore(root, func(rows []AlertRecord) ([]AlertRecord, error) {
		for i, old := range rows {
			if key == "" || old.Key != key || old.State != "open" {
				continue
			}
			row.ID, row.FirstSeen, row.Count = old.ID, old.FirstSeen, old.Count+1
			row.AcknowledgedAt, row.AcknowledgedBy = old.AcknowledgedAt, old.AcknowledgedBy
			row.InitialEvent = old.InitialEvent
			if row.InitialEvent.Event == "" {
				row.InitialEvent = old.Event
			}
			if !recovering {
				row.SilencedUntil = old.SilencedUntil
				suppressed = old.SilencedUntil > event.Timestamp
			}
			rows = append(rows[:i], rows[i+1:]...)
			break
		}
		row.Event.ID, row.Event.AlertID = revision, row.ID
		if row.InitialEvent.Event == "" {
			row.InitialEvent = row.Event
		}
		row.Delivery = AlertDelivery{Pending: deliveries, Suppressed: suppressed}
		if suppressed {
			row.Delivery.Pending = 0
			row.Delivery.Skipped = deliveries
		}
		return append([]AlertRecord{row}, rows...), nil
	})
	if err != nil {
		return nil, false, err
	}
	return &alertDeliveryRef{root: root, id: row.ID, revision: revision}, suppressed, nil
}

// publishAlert 返回事件是否已写入。关联告警写入失败时交给检测器重试，
// 一次性事件仍尽力投递，以便接收端能收到无法重试的事件。
func publishAlert(hooks []*config.WebhookConfig, key string, evt *Event) bool {
	event := *evt
	if event.Timestamp == 0 {
		event.Timestamp = time.Now().Unix()
	}
	if event.Source == "" {
		event.Source = "isrvd"
	}
	deliveries := 0
	for _, hook := range hooks {
		if hook != nil {
			deliveries++
		}
	}
	ref, suppressed, err := recordAlert(alertRoot(), key, event, deliveries)
	if err != nil {
		logman.Warn("persist alert failed", "event", event.Event, "key", key, "error", err)
		if key != "" {
			return false
		}
	} else {
		event.delivery = ref
		event.ID, event.AlertID = ref.revision, ref.id
	}
	if !suppressed {
		sendTo(hooks, key, &event)
	}
	return err == nil
}

// deliveryFinished 使用事件版本防止旧投递结果覆盖更新后的告警状态。
func deliveryFinished(ref *alertDeliveryRef, outcome string) {
	if ref == nil {
		return
	}
	_, err := alertStore(ref.root, func(rows []AlertRecord) ([]AlertRecord, error) {
		for i := range rows {
			row := &rows[i]
			if row.ID != ref.id || row.Revision != ref.revision || row.Delivery.Pending <= 0 {
				continue
			}
			row.Delivery.Pending--
			switch outcome {
			case "success":
				row.Delivery.Succeeded++
			case "failed":
				row.Delivery.Failed++
			default:
				row.Delivery.Skipped++
			}
			return rows, nil
		}
		return nil, ErrAlertNotFound
	})
	if err != nil && !errors.Is(err, ErrAlertNotFound) {
		logman.Warn("persist alert delivery failed", "error", err)
	}
}

// AlertList 返回最近的告警记录，包含已恢复事件。
func AlertList(state string, limit int) ([]AlertRecord, error) {
	return listAlerts(alertRoot(), state, limit)
}

func listAlerts(root, state string, limit int) ([]AlertRecord, error) {
	rows, err := alertStore(root, nil)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > alertRecordLimit {
		limit = alertRecordLimit
	}
	result := make([]AlertRecord, 0, min(limit, len(rows)))
	// 留出一个投递窗口用于写入或排队。仅在读取时转换，迟到的结果仍可正常保存。
	expiredBefore := time.Now().Add(-2 * webhookMaxAge).Unix()
	for _, row := range rows {
		if state != "" && row.State != state {
			continue
		}
		if row.Event.Timestamp < expiredBefore {
			row.Delivery.Unknown, row.Delivery.Pending = row.Delivery.Pending, 0
		}
		result = append(result, row)
		if len(result) == limit {
			break
		}
	}
	return result, nil
}

// AlertAction 确认、静默一小时、解除静默或人工关闭；不修改实际资源。
func AlertAction(id, action, username string) error {
	return updateAlert(alertRoot(), id, action, username, time.Now().Unix())
}

func updateAlert(root, id, action, username string, now int64) error {
	_, err := alertStore(root, func(rows []AlertRecord) ([]AlertRecord, error) {
		for i := range rows {
			row := &rows[i]
			if row.ID != id {
				continue
			}
			switch action {
			case "ack":
				if row.AcknowledgedAt == 0 {
					row.AcknowledgedAt, row.AcknowledgedBy = now, username
				}
			case "silence":
				if row.State != "open" {
					return nil, ErrAlertAction
				}
				row.SilencedUntil = now + 3600
			case "unsilence":
				row.SilencedUntil = 0
			case "close":
				if row.State != "open" {
					return nil, ErrAlertAction
				}
				row.State, row.SilencedUntil = "closed", 0
			default:
				return nil, ErrAlertAction
			}
			return rows, nil
		}
		return nil, ErrAlertNotFound
	})
	return err
}
