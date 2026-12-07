package meta

const CONF_SUFFIX = "Conf"

type Serializer interface {
	Serialize() any
}
