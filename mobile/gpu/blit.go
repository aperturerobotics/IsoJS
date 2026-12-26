package gpu

// Blit caches per-device-generation blit pipelines keyed by target texture format.
type Blit struct {
	generation   uint64
	ready        bool
	lastFormat   string
	lastPipeline any
	pipelines    map[string]any
}

// Draw blits src into dst with format, rebuilding cached pipelines on device change.
func (b *Blit) Draw(dev *Dev, enc PresentEncoder, src, dst PresentTexture, format string) {
	// Rebuild pipeline cache whenever the device generation changes.
	if !b.ready || b.generation != dev.Generation {
		b.generation = dev.Generation
		b.ready = true
		b.lastFormat = ""
		b.lastPipeline = nil
		clear(b.pipelines)
	}
	var pl any
	if b.lastPipeline != nil && b.lastFormat == format {
		pl = b.lastPipeline
	} else {
		var ok bool
		pl, ok = b.pipelines[format]
		if !ok {
			if b.pipelines == nil {
				b.pipelines = make(map[string]any, 2)
			}
			pl = dev.Device.CreateBlitPipeline(format)
			b.pipelines[format] = pl
		}
		b.lastFormat = format
		b.lastPipeline = pl
	}
	enc.BlitTexture(src, dst, format, pl)
}
