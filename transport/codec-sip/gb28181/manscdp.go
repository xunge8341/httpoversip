package gb28181

import (
	"encoding/xml"
	"strings"
)

const ContentType = "Application/MANSCDP+xml"

type HeaderKV struct {
	Key   string `xml:"Key,attr,omitempty" json:"key,omitempty"`
	Value string `xml:",chardata" json:"value,omitempty"`
}
type CatalogDevice struct {
	DeviceID                        string `xml:"DeviceID" json:"device_id"`
	Name                            string `xml:"Name,omitempty" json:"name,omitempty"`
	Status                          string `xml:"Status,omitempty" json:"status,omitempty"`
	MethodList                      string `xml:"MethodList,omitempty" json:"method_list,omitempty"`
	ResponseMode                    string `xml:"ResponseMode,omitempty" json:"response_mode,omitempty"`
	SupportsRequestFragmentation    bool   `xml:"SupportsRequestFragmentation,omitempty" json:"supports_request_fragmentation,omitempty"`
	SupportsRequestBodyEncodingGzip bool   `xml:"SupportsRequestBodyEncodingGzip,omitempty" json:"supports_request_body_encoding_gzip,omitempty"`
	MaxInlineResponseBody           int64  `xml:"MaxInlineResponseBody,omitempty" json:"max_inline_response_body,omitempty"`
	MaxRequestBody                  int64  `xml:"MaxRequestBody,omitempty" json:"max_request_body,omitempty"`
}
type CatalogNotify struct {
	XMLName    xml.Name        `xml:"Notify"`
	CmdType    string          `xml:"CmdType"`
	SN         int             `xml:"SN"`
	DeviceID   string          `xml:"DeviceID"`
	SumNum     int             `xml:"SumNum"`
	DeviceList []CatalogDevice `xml:"DeviceList>Item,omitempty"`
}
type CatalogQuery struct {
	XMLName  xml.Name `xml:"Query"`
	CmdType  string   `xml:"CmdType"`
	SN       int      `xml:"SN"`
	DeviceID string   `xml:"DeviceID"`
}
type KeepaliveNotify struct {
	XMLName  xml.Name `xml:"Notify"`
	CmdType  string   `xml:"CmdType"`
	SN       int      `xml:"SN"`
	DeviceID string   `xml:"DeviceID"`
	Status   string   `xml:"Status,omitempty"`
}
type DeviceControl struct {
	XMLName         xml.Name   `xml:"Control"`
	CmdType         string     `xml:"CmdType"`
	SN              int        `xml:"SN"`
	DeviceID        string     `xml:"DeviceID"`
	TunnelStage     string     `xml:"TunnelStage,omitempty"`
	RequestID       string     `xml:"RequestID,omitempty"`
	Method          string     `xml:"Method,omitempty"`
	RequestPath     string     `xml:"RequestPath,omitempty"`
	RawQuery        string     `xml:"RawQuery,omitempty"`
	ResponseMode    string     `xml:"ResponseMode,omitempty"`
	StatusCode      int        `xml:"StatusCode,omitempty"`
	Reason          string     `xml:"Reason,omitempty"`
	ContentLength   int64      `xml:"ContentLength,omitempty"`
	BodyLength      int64      `xml:"BodyLength,omitempty"`
	ChunkIndex      int        `xml:"ChunkIndex,omitempty"`
	ChunkTotal      int        `xml:"ChunkTotal,omitempty"`
	ChunkOffset     int64      `xml:"ChunkOffset,omitempty"`
	BodySHA256      string     `xml:"BodySHA256,omitempty"`
	BodyEncoding    string     `xml:"BodyEncoding,omitempty" json:"body_encoding,omitempty"`
	IntentID        string     `xml:"IntentID,omitempty" json:"intent_id,omitempty"`
	RelatedCode     string     `xml:"RelatedCode,omitempty" json:"related_code,omitempty"`
	PendingWindowMS int        `xml:"PendingWindowMS,omitempty" json:"pending_window_ms,omitempty"`
	Headers         []HeaderKV `xml:"Headers>Header,omitempty"`
	RequestMetadata []HeaderKV `xml:"RequestMetadata>Meta,omitempty" json:"request_metadata,omitempty"`
	BodyBase64      string     `xml:"BodyBase64,omitempty"`
	BodyContentType string     `xml:"BodyContentType,omitempty"`
}

func Marshal(v any) ([]byte, error) { return xml.Marshal(v) }
func DetectCmdType(body []byte) string {
	var item struct {
		CmdType string `xml:"CmdType"`
	}
	if err := xml.Unmarshal(body, &item); err != nil {
		return ""
	}
	return strings.TrimSpace(item.CmdType)
}
func ParseCatalog(body []byte) (CatalogNotify, error) {
	var item CatalogNotify
	return item, xml.Unmarshal(body, &item)
}
func ParseKeepalive(body []byte) (KeepaliveNotify, error) {
	var item KeepaliveNotify
	return item, xml.Unmarshal(body, &item)
}
func ParseCatalogQuery(body []byte) (CatalogQuery, error) {
	var item CatalogQuery
	return item, xml.Unmarshal(body, &item)
}
func ParseDeviceControl(body []byte) (DeviceControl, error) {
	var item DeviceControl
	return item, xml.Unmarshal(body, &item)
}
