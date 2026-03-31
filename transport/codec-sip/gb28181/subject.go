package gb28181

import "strings"

type Subject struct {
	SenderDeviceID  string
	SenderChannelID string
	TargetDeviceID  string
	TargetChannelID string
	Raw             string
}

func ParseSubject(value string) Subject {
	value = strings.TrimSpace(value)
	subject := Subject{Raw: value}
	if value == "" {
		return subject
	}
	parts := strings.Split(value, ":")
	if len(parts) != 2 {
		return subject
	}
	left := strings.Fields(strings.TrimSpace(parts[0]))
	right := strings.Fields(strings.TrimSpace(parts[1]))
	if len(left) > 0 {
		subject.SenderDeviceID = left[0]
	}
	if len(left) > 1 {
		subject.SenderChannelID = left[1]
	}
	if len(right) > 0 {
		subject.TargetDeviceID = right[0]
	}
	if len(right) > 1 {
		subject.TargetChannelID = right[1]
	}
	return subject
}
