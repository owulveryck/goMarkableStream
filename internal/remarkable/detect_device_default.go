//go:build !rmmove || !linux || !arm64

package remarkable

func DetectDevice() (DeviceModel, string, error) {
	return Model, Model.String(), nil
}
