package builders

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

const (
	// browserPolicyDirectory is where Chromium reads administrator policy from.
	// The image already ships two files here — one of them blocks file:// — so
	// this is a mechanism the desktop depends on rather than one being invented.
	browserPolicyDirectory = "/etc/chromium/policies/managed"
	// browserPolicyFileName sorts after every file the image ships, and that is
	// the whole point of the name.
	//
	// Chromium reads the directory in alphabetical order and lets later files
	// overwrite earlier ones for the same policy. Named "kasm-manager.json" this
	// landed before the image's "urlblocklist.json", whose URLBlocklist of
	// ["file://*"] then replaced our ["*"] wholesale — the desktops looked
	// configured, the file was on disk, and every site still opened.
	//
	// Ours therefore has to win, which also means it must carry the file://
	// restriction the image's file would otherwise provide. "*" covers it.
	browserPolicyFileName = "zz-kasm-manager.json"
	browserPolicyKey      = "policy.json"
	browserPolicyVolume   = "browser-policy"
	// BrowserPolicyChecksumAnnotation rolls the desktop when the policy changes.
	// A file mounted with subPath never sees ConfigMap updates, and a policy is
	// only read at browser start, so without this an edited allowlist would sit
	// in the cluster with no effect on anybody already running.
	BrowserPolicyChecksumAnnotation = "kasm.wellspiking.ai/browserPolicyChecksum"
)

// BrowserPolicyConfigMapName is the ConfigMap holding one workspace's policy.
func BrowserPolicyConfigMapName(workspaceName string) string {
	return workspaceName + "-browser-policy"
}

// BuildBrowserPolicy renders the Chromium policy for a workspace, or nil when
// the workspace places no restriction on where its browser may go.
func BuildBrowserPolicy(workspace *kasmv1alpha1.KasmWorkspace) *corev1.ConfigMap {
	document, ok := browserPolicyDocument(workspace)
	if !ok {
		return nil
	}
	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:            BrowserPolicyConfigMapName(workspace.Name),
			Namespace:       workspace.Namespace,
			Labels:          labelsFor(workspace),
			OwnerReferences: ownerReferencesFor(workspace),
		},
		Data: map[string]string{browserPolicyKey: document},
	}
}

// BrowserPolicyChecksum identifies the policy a pod was started with. Empty when
// there is no policy, so adding one and removing it again both roll the desktop.
func BrowserPolicyChecksum(workspace *kasmv1alpha1.KasmWorkspace) string {
	document, ok := browserPolicyDocument(workspace)
	if !ok {
		return ""
	}
	sum := sha256.Sum256([]byte(document))
	return hex.EncodeToString(sum[:])[:16]
}

// browserPolicyDocument renders the policy JSON Chromium expects.
//
// Allowlist entries win over blocklist entries in Chromium, which is what makes
// the usual shape — block everything, then permit the few sites people need —
// express itself as both lists at once.
func browserPolicyDocument(workspace *kasmv1alpha1.KasmWorkspace) (string, bool) {
	policy := workspace.Spec.BrowserPolicy
	if policy == nil || (len(policy.AllowedURLs) == 0 && len(policy.BlockedURLs) == 0) {
		return "", false
	}
	document := map[string][]string{}
	if len(policy.BlockedURLs) > 0 {
		document["URLBlocklist"] = policy.BlockedURLs
	}
	if len(policy.AllowedURLs) > 0 {
		document["URLAllowlist"] = policy.AllowedURLs
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		// Only string slices go in, so this cannot fail; treating it as "no
		// policy" would silently drop a restriction, which is the wrong way to
		// fail for something whose job is to restrict.
		return "", false
	}
	return string(encoded), true
}

// browserPolicyVolumes returns the volume and mount that place the policy file
// beside the image's own, or nothing when the workspace has no policy.
func browserPolicyVolumes(
	workspace *kasmv1alpha1.KasmWorkspace,
) (*corev1.Volume, *corev1.VolumeMount) {
	if _, ok := browserPolicyDocument(workspace); !ok {
		return nil, nil
	}
	volume := &corev1.Volume{
		Name: browserPolicyVolume,
		VolumeSource: corev1.VolumeSource{
			ConfigMap: &corev1.ConfigMapVolumeSource{
				LocalObjectReference: corev1.LocalObjectReference{
					Name: BrowserPolicyConfigMapName(workspace.Name),
				},
			},
		},
	}
	mount := &corev1.VolumeMount{
		Name: browserPolicyVolume,
		// subPath so only this one file appears: mounting the directory would
		// hide the policies the image ships, including the one blocking file://.
		MountPath: browserPolicyDirectory + "/" + browserPolicyFileName,
		SubPath:   browserPolicyKey,
		ReadOnly:  true,
	}
	return volume, mount
}
