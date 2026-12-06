package main

const defaultHTTPPort = "8080"

// DBConfig is the part of the settings the migrate subcommand needs.
type DBConfig struct {
	DBURL string `env:"DB_URL,required"`
}

// Config holds the settings of the subscription service, read from environment variables.
type Config struct {
	HTTPPort         string `env:"APP_HTTP_PORT"        envDefault:"8080"`
	DBURL            string `env:"DB_URL,required"`
	APIKey           string `env:"APP_API_KEY,required"`
	TrackingGRPCAddr string `env:"TRACKING_GRPC_ADDR"   envDefault:"localhost:9090"`
	RedisHost        string `env:"REDIS_HOST,required"`
	RedisPort        string `env:"REDIS_PORT"           envDefault:"6379"`
	RedisPassword    string `env:"REDIS_PASSWORD"`
	RateLimit        string `env:"RATE_LIMIT"           envDefault:"10-S"`
	// TrustedProxies lists the IPs or CIDRs of reverse proxies whose X-Forwarded-For is believed.
	// Empty (the default) means none: the client address is the TCP peer.
	TrustedProxies []string `env:"TRUSTED_PROXIES" envSeparator:","`
	// PprofAddr is the address of the profiler server (ADR-0018); empty (the default) means no profiler.
	PprofAddr string `env:"PPROF_ADDR"`
}
