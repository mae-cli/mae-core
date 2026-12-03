package tools

import (
	"context"
	"encoding/json"
	"time"
)

type getTime struct{}

type timeOutput struct {
	Timestamp string `json:"timestamp"`
	Date      string `json:"date"`
	Time      string `json:"time"`
	DayOfWeek string `json:"day_of_week"`
	Timezone  string `json:"timezone"`
}

func GetTime() Tool { return getTime{} }

func (t getTime) Name() string        { return NameGetTime }
func (t getTime) Description() string { return "Get the current date, time, and day of the week." }
func (t getTime) Destructive() bool   { return false }
func (t getTime) Schema() json.RawMessage {
	return json.RawMessage(`{ "type": "object", "properties": {} }`)
}

func (t getTime) Execute(_ context.Context, _ json.RawMessage) (string, error) {
	now := time.Now()
	zone, _ := now.Zone()

	out := timeOutput{
		Timestamp: now.Format(time.RFC3339),
		Date:      now.Format("2006-01-02"),
		Time:      now.Format("15:04:05"),
		DayOfWeek: now.Weekday().String(),
		Timezone:  zone,
	}

	bytes, err := json.Marshal(out)
	if err != nil {
		return "", err
	}

	return string(bytes), nil
}
