package server

type ServerConfig struct {
	ServiceName string `env:"SERVICE_NAME,required"`
}
