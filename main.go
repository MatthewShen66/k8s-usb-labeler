package main

import (
	"k8s-usb-labeler/pkg/labeler"
	"os"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/klog/v2"
)

func main() {
	config, err := clientcmd.BuildConfigFromFlags("", clientcmd.RecommendedHomeFile)
	if err != nil {
		klog.Warningf("Error building kubeconfig: %s. Will try in-cluster config.", err.Error())
		config, err = rest.InClusterConfig()
		if err != nil {
			klog.Fatalf("Failed to get in-cluster config: %v", err)
		}
	}
	klog.InitFlags(nil)

	nodeName := os.Getenv("NODE_NAME")
	if nodeName == "" {
		klog.Fatal("NODE_NAME environment variable not set. Please set it using the Downward API.")
	}

	clientSet, err := kubernetes.NewForConfig(config)
	if err != nil {
		klog.Fatalf("Failed to create clientSet: %v", err)
	}

	klog.Infof("Starting k8s-usb-labeler on node: %s", nodeName)

	if err := labeler.MonitorAndLabel(clientSet, nodeName); err != nil {
		klog.Fatalf("Error during monitoring and labeling: %v", err)
	}
}
