package configs

var (
	useHeadless = true

	binPath = ""

	// cdpURL 连接已有浏览器的 CDP WebSocket URL
	cdpURL = ""
)

func InitHeadless(h bool) {
	useHeadless = h
}

// IsHeadless 是否无头模式。
func IsHeadless() bool {
	return useHeadless
}

func SetBinPath(b string) {
	binPath = b
}

func GetBinPath() string {
	return binPath
}

func InitCdpURL(url string) {
	cdpURL = url
}

// GetCdpURL 获取 CDP URL，非空时连接已有浏览器而不启动新的
func GetCdpURL() string {
	return cdpURL
}
