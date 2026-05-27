package labeler

import (
	"context"
	"fmt"
	"k8s-usb-labeler/pkg/netlink"
	"strconv"
	"strings"

	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/klog/v2"
)

// normalizeHexID ensures that a hex string ID (like "46d" or "046d")
// is always returned as a 4-digit, zero-padded, lowercase string (e.g., "046d").
func normalizeHexID(id string) (string, error) {
	val, err := strconv.ParseInt(id, 16, 64)
	if err != nil {
		return "", fmt.Errorf("invalid hex ID '%s': %w", id, err)
	}
	return fmt.Sprintf("%04x", val), nil
}

func MonitorAndLabel(clientset *kubernetes.Clientset, nodeName string) error {
	conn := new(netlink.UEventConn)
	if err := conn.Connect(netlink.UdevEvent); err != nil {
		return fmt.Errorf("unable to connect to Netlink Kobject UEvent socket: %w", err)
	}
	defer conn.Close()

	queue := make(chan netlink.UEvent)
	errors := make(chan error)
	quit := conn.Monitor(queue, errors, nil)
	defer close(quit)

	klog.Info("Monitoring UEvent kernel messages...")

	for {
		select {
		case uevent := <-queue:
			if uevent.Action == "add" {
				handleDeviceAdd(clientset, nodeName, uevent)
			} else if uevent.Action == "remove" {
				handleDeviceRemove(clientset, nodeName, uevent)
			}
		case err := <-errors:
			klog.Errorf("UEvent error: %v", err)
		}
	}
}

func handleDeviceAdd(clientset *kubernetes.Clientset, nodeName string, uevent netlink.UEvent) {
	vendorID, okV := uevent.Env["ID_VENDOR_ID"]
	productID, okP := uevent.Env["ID_MODEL_ID"]

	if !okV || !okP {
		return
	}

	normVendorID, err := normalizeHexID(vendorID)
	if err != nil {
		klog.Warningf("Skipping add event, could not normalize vendor ID: %v", err)
		return
	}
	normProductID, err := normalizeHexID(productID)
	if err != nil {
		klog.Warningf("Skipping add event, could not normalize product ID: %v", err)
		return
	}

	klog.Infof("Device Add event detected. Normalized VID: %s, PID: %s. Applying labels...", normVendorID, normProductID)

	baseLabelKey := fmt.Sprintf("usb.k8s.io/%s_%s", normVendorID, normProductID)
	patchLabel(clientset, nodeName, baseLabelKey, "true")

	if serial, ok := uevent.Env["ID_SERIAL_SHORT"]; ok {
		patchLabel(clientset, nodeName, fmt.Sprintf("%s.serial", baseLabelKey), serial)
	}
	if vendor, ok := uevent.Env["ID_VENDOR"]; ok {
		patchLabel(clientset, nodeName, fmt.Sprintf("%s.vendor", baseLabelKey), vendor)
	}
	if model, ok := uevent.Env["ID_MODEL"]; ok {
		patchLabel(clientset, nodeName, fmt.Sprintf("%s.model", baseLabelKey), model)
	}
}

func handleDeviceRemove(clientset *kubernetes.Clientset, nodeName string, uevent netlink.UEvent) {
	var vendorID, productID string

	if product, ok := uevent.Env["PRODUCT"]; ok {
		parts := strings.Split(product, "/")
		if len(parts) >= 2 {
			vendorID = parts[0]
			productID = parts[1]
		}
	}

	if vendorID == "" || productID == "" {
		return
	}

	normVendorID, err := normalizeHexID(vendorID)
	if err != nil {
		klog.Warningf("Skipping remove event, could not normalize vendor ID: %v", err)
		return
	}
	normProductID, err := normalizeHexID(productID)
	if err != nil {
		klog.Warningf("Skipping remove event, could not normalize product ID: %v", err)
		return
	}

	klog.Infof("Device Remove event detected. Inferred and Normalized VID: %s, PID: %s. Removing labels...", normVendorID, normProductID)

	baseLabelKey := fmt.Sprintf("usb.k8s.io/%s_%s", normVendorID, normProductID)

	removeLabel(clientset, nodeName, baseLabelKey)
	removeLabel(clientset, nodeName, fmt.Sprintf("%s.serial", baseLabelKey))
	removeLabel(clientset, nodeName, fmt.Sprintf("%s.vendor", baseLabelKey))
	removeLabel(clientset, nodeName, fmt.Sprintf("%s.model", baseLabelKey))
}

func patchLabel(clientset *kubernetes.Clientset, nodeName, key, value string) {
	klog.Infof("Applying label: %s=%s", key, value)
	patchPayload := fmt.Sprintf(`{"metadata":{"labels":{"%s":"%s"}}}`, key, value)
	node, err := clientset.CoreV1().Nodes().Patch(context.TODO(), nodeName, types.MergePatchType, []byte(patchPayload), v1.PatchOptions{})
	if err != nil {
		klog.Errorf("Failed to patch node %s with label %s=%s: %v", nodeName, key, value, err)
		return
	}
	if appliedValue, ok := node.Labels[key]; ok && appliedValue == value {
		klog.Infof("Successfully verified label %s=%s on node %s", key, appliedValue, nodeName)
	} else {
		klog.Warningf("Attempted to apply label %s=%s, but verification failed. Current value: %s", key, value, appliedValue)
	}
}

func removeLabel(clientset *kubernetes.Clientset, nodeName, key string) {
	patchPayload := fmt.Sprintf(`{"metadata":{"labels":{"%s":null}}}`, key)
	node, err := clientset.CoreV1().Nodes().Patch(context.TODO(), nodeName, types.MergePatchType, []byte(patchPayload), v1.PatchOptions{})
	if err != nil {
		klog.Warningf("Failed to remove label %s from node %s (this may be expected if the label was already gone): %v", key, nodeName, err)
		return
	}

	if _, ok := node.Labels[key]; !ok {
		klog.Infof("Successfully removed and verified label %s from node %s", key, nodeName)
	} else {
		klog.Warningf("Attempted to remove label %s from node %s, but it still exists with value: %s", key, nodeName, node.Labels[key])
	}
}
