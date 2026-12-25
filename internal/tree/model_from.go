package tree

const (
	ModelOfIdentity = "identity"
	ModelPicked     = "picked"
	ModelDefault    = "default"
	ModelUnnamed    = "none"
)

func FollowsIdentity(from string) bool { return from == ModelOfIdentity || from == ModelUnnamed }
