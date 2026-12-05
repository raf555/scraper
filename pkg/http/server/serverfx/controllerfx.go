package serverfx

import (
	"fmt"

	"github.com/raf555/scraper/pkg/http/server"
	"go.uber.org/fx"
)

func AnnotateController[T server.RouterRegistrar](provider func(T) server.RouterRegistrar, opts ...fx.Annotation) fx.Option {
	opt := []fx.Annotation{
		fx.As(new(server.RouterRegistrar)),
		fx.ResultTags(`group:"http.controllers"`),
	}
	opt = append(opt, opts...)

	return fx.Provide(
		fx.Annotate(
			provider,
			opt...,
		),
	)
}

func ControllerProvider[T server.RouterRegistrar, P any](constructor func(P) (T, error), opts ...fx.Annotation) fx.Option {
	opt := []fx.Annotation{
		fx.As(new(server.RouterRegistrar)),
		fx.ResultTags(`group:"http.controllers"`),
	}
	opt = append(opt, opts...)

	return fx.Provide(
		fx.Annotate(
			constructor,
			opt...,
		),
	)
}

func ControllerProviderLegacy(constructor any, opts ...fx.Annotation) fx.Option {
	return ControllerProviderLegacyWithGroupName(server.ControllerGroupNameDefault, constructor, opts...)
}

func ControllerProviderLegacyWithGroupName(name server.ControllerGroupName, constructor any, opts ...fx.Annotation) fx.Option {
	opt := []fx.Annotation{
		fx.As(new(server.RouterRegistrar)),
		fx.ResultTags(fmt.Sprintf(`group:"%s"`, name)),
	}
	opt = append(opt, opts...)

	return fx.Provide(
		fx.Annotate(
			constructor,
			opt...,
		),
	)
}
