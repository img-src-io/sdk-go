package components

type AvailableFormats struct {
	// WebP format URL
	Webp string `json:"webp"`
	// AVIF format URL
	Avif string `json:"avif"`
	// JPEG format URL
	Jpeg string `json:"jpeg"`
	// PNG format URL
	Png string `json:"png"`
	// JXL format URL
	Jxl string `json:"jxl"`
}

func (a *AvailableFormats) GetWebp() string {
	if a == nil {
		return ""
	}
	return a.Webp
}

func (a *AvailableFormats) GetAvif() string {
	if a == nil {
		return ""
	}
	return a.Avif
}

func (a *AvailableFormats) GetJpeg() string {
	if a == nil {
		return ""
	}
	return a.Jpeg
}

func (a *AvailableFormats) GetPng() string {
	if a == nil {
		return ""
	}
	return a.Png
}

func (a *AvailableFormats) GetJxl() string {
	if a == nil {
		return ""
	}
	return a.Jxl
}
