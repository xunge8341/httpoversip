package gb28181

import "strings"

func BuildCatalogQuery(deviceID string, sn int) []byte {
	body, err := Marshal(CatalogQuery{CmdType: "Catalog", SN: sn, DeviceID: strings.TrimSpace(deviceID)})
	if err != nil {
		return nil
	}
	return body
}
func BuildKeepalive(deviceID string, sn int, status string) []byte {
	body, err := Marshal(KeepaliveNotify{CmdType: "Keepalive", SN: sn, DeviceID: strings.TrimSpace(deviceID), Status: strings.TrimSpace(status)})
	if err != nil {
		return nil
	}
	return body
}
