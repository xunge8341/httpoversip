package transport

import (
	transportcodec "httpoversip/transport/codec"
	codechttp "httpoversip/transport/codec-http"
	codecrtp "httpoversip/transport/codec-rtp"
	codecsip "httpoversip/transport/codec-sip"
)

func NewDefaultCodecRegistry() *transportcodec.Registry {
	registry := transportcodec.NewRegistry()
	_ = registry.Register(codechttp.NewCodec())
	_ = registry.Register(codecsip.NewCodec())
	_ = registry.Register(codecrtp.NewCodec())
	return registry
}
