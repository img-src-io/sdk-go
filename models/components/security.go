package components

type Security struct {
	BearerAuth string `security:"scheme,type=http,subtype=bearer,name=Authorization"`
}

func (s *Security) GetBearerAuth() string {
	if s == nil {
		return ""
	}
	return s.BearerAuth
}
