package spider

import (
	"errors"
	"sync"

	"github.com/deepestblack/fantairuan/sdk/clouddriveprovider"
	"github.com/deepestblack/fantairuan/sdk/liveprovider"
)

var (
	registryMu         sync.Mutex
	registeredSpider   Spider
	registeredLive     liveprovider.Provider
	registeredDanmaku  DanmakuProvider
	registeredCloud    clouddriveprovider.Provider
	registeredMetadata Metadata
	hasRegistration    bool
)

// Register makes a spider available to the WASM reactor. It is called from
// plugin init(); Serve only drives the local conformance harness.
func Register(spider Spider, metadata Metadata) error {
	if spider == nil {
		return errors.New("spider must not be nil")
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	if registeredSpider != nil {
		return errors.New("vod spider already registered")
	}
	registeredSpider = spider
	registeredMetadata = metadata
	hasRegistration = true
	return nil
}

// RegisterLive attaches the Live Provider of the same WASM module.
func RegisterLive(provider liveprovider.Provider) error {
	if provider == nil {
		return errors.New("live provider must not be nil")
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	if registeredLive != nil {
		return errors.New("live provider already registered")
	}
	registeredLive = provider
	hasRegistration = true
	return nil
}

// RegisterDanmaku attaches the Danmaku Provider of the same WASM module.
func RegisterDanmaku(provider DanmakuProvider) error {
	if provider == nil {
		return errors.New("danmaku provider must not be nil")
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	if registeredDanmaku != nil {
		return errors.New("danmaku provider already registered")
	}
	registeredDanmaku = provider
	hasRegistration = true
	return nil
}

// RegisterCloudDrive attaches the CloudDrive Provider of the same WASM module.
func RegisterCloudDrive(provider clouddriveprovider.Provider) error {
	if provider == nil {
		return errors.New("cloud drive provider must not be nil")
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	if registeredCloud != nil {
		return errors.New("cloud drive provider already registered")
	}
	registeredCloud = provider
	hasRegistration = true
	return nil
}

func registered() (Spider, liveprovider.Provider, DanmakuProvider, clouddriveprovider.Provider, Metadata, bool) {
	registryMu.Lock()
	defer registryMu.Unlock()
	return registeredSpider, registeredLive, registeredDanmaku, registeredCloud, registeredMetadata, hasRegistration
}
