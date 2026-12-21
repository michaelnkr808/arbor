//go:build live

package app

func hideRealPrograms() func() {
	return func() {}
}
