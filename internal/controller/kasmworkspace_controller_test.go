/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

var _ = Describe("KasmWorkspace Controller", func() {
	var (
		namespace  *corev1.Namespace
		reconciler *KasmWorkspaceReconciler
	)

	BeforeEach(func() {
		namespace = &corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{GenerateName: "kasm-controller-"},
		}
		Expect(k8sClient.Create(ctx, namespace)).To(Succeed())
		reconciler = &KasmWorkspaceReconciler{
			Client: k8sClient,
			Scheme: scheme.Scheme,
		}
	})

	AfterEach(func() {
		Expect(k8sClient.Delete(context.Background(), namespace)).To(Succeed())
	})

	It("creates the managed resources", func() {
		workspace := controllerFixture(namespace.Name, "browser-1")
		Expect(k8sClient.Create(ctx, workspace)).To(Succeed())

		reconcileWorkspace(ctx, reconciler, workspace)

		expectObjectExists(&corev1.Secret{}, namespace.Name, "browser-1-credentials")
		expectObjectExists(&corev1.PersistentVolumeClaim{}, namespace.Name, "browser-1-data")
		expectObjectExists(&appsv1.Deployment{}, namespace.Name, "browser-1")
		expectObjectExists(&corev1.Service{}, namespace.Name, "browser-1")

		current := &kasmv1alpha1.KasmWorkspace{}
		Expect(k8sClient.Get(
			ctx,
			types.NamespacedName{Namespace: namespace.Name, Name: workspace.Name},
			current,
		)).To(Succeed())
		Expect(current.Finalizers).To(ContainElement(workspaceFinalizer))
		Expect(current.Status.Phase).To(Equal(kasmv1alpha1.WorkspacePhaseCreating))
		Expect(current.Status.ObservedGeneration).To(Equal(current.Generation))
	})

	It("is idempotent", func() {
		workspace := controllerFixture(namespace.Name, "browser-idempotent")
		Expect(k8sClient.Create(ctx, workspace)).To(Succeed())
		reconcileWorkspace(ctx, reconciler, workspace)

		before := &appsv1.Deployment{}
		key := types.NamespacedName{Namespace: namespace.Name, Name: workspace.Name}
		Expect(k8sClient.Get(ctx, key, before)).To(Succeed())

		reconcileWorkspace(ctx, reconciler, workspace)

		after := &appsv1.Deployment{}
		Expect(k8sClient.Get(ctx, key, after)).To(Succeed())
		Expect(after.ResourceVersion).To(Equal(before.ResourceVersion))
	})

	It("stops and starts by changing replicas", func() {
		workspace := controllerFixture(namespace.Name, "browser-lifecycle")
		workspace.Spec.DesiredState = kasmv1alpha1.DesiredStateStopped
		Expect(k8sClient.Create(ctx, workspace)).To(Succeed())
		reconcileWorkspace(ctx, reconciler, workspace)

		deployment := &appsv1.Deployment{}
		key := types.NamespacedName{Namespace: namespace.Name, Name: workspace.Name}
		Expect(k8sClient.Get(ctx, key, deployment)).To(Succeed())
		Expect(*deployment.Spec.Replicas).To(Equal(int32(0)))

		current := &kasmv1alpha1.KasmWorkspace{}
		Expect(k8sClient.Get(ctx, key, current)).To(Succeed())
		current.Spec.DesiredState = kasmv1alpha1.DesiredStateRunning
		Expect(k8sClient.Update(ctx, current)).To(Succeed())
		reconcileWorkspace(ctx, reconciler, current)

		Expect(k8sClient.Get(ctx, key, deployment)).To(Succeed())
		Expect(*deployment.Spec.Replicas).To(Equal(int32(1)))
	})

	It("retains the PVC when the workspace is deleted", func() {
		workspace := controllerFixture(namespace.Name, "browser-delete")
		Expect(k8sClient.Create(ctx, workspace)).To(Succeed())
		reconcileWorkspace(ctx, reconciler, workspace)

		key := types.NamespacedName{Namespace: namespace.Name, Name: workspace.Name}
		current := &kasmv1alpha1.KasmWorkspace{}
		Expect(k8sClient.Get(ctx, key, current)).To(Succeed())
		Expect(k8sClient.Delete(ctx, current)).To(Succeed())

		reconcileWorkspace(ctx, reconciler, current)

		Eventually(func() bool {
			err := k8sClient.Get(ctx, key, &kasmv1alpha1.KasmWorkspace{})
			return apierrors.IsNotFound(err)
		}).Should(BeTrue())
		expectObjectExists(
			&corev1.PersistentVolumeClaim{},
			namespace.Name,
			"browser-delete-data",
		)
	})

	It("refuses to overwrite an unrelated Deployment", func() {
		workspace := controllerFixture(namespace.Name, "browser-conflict")
		Expect(k8sClient.Create(ctx, workspace)).To(Succeed())
		Expect(k8sClient.Create(ctx, &appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:      workspace.Name,
				Namespace: namespace.Name,
			},
			Spec: appsv1.DeploymentSpec{
				Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "unrelated"}},
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "unrelated"}},
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{Name: "unrelated", Image: "nginx:stable"}},
					},
				},
			},
		})).To(Succeed())

		_, err := reconciler.Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{
				Namespace: workspace.Namespace,
				Name:      workspace.Name,
			},
		})
		Expect(err).To(MatchError(ContainSubstring("is not managed by kasm-manager")))

		deployment := &appsv1.Deployment{}
		Expect(k8sClient.Get(
			ctx,
			types.NamespacedName{Namespace: namespace.Name, Name: workspace.Name},
			deployment,
		)).To(Succeed())
		Expect(deployment.Spec.Template.Spec.Containers[0].Image).To(Equal("nginx:stable"))
	})

	It("creates an Ingress only for Ingress access", func() {
		workspace := controllerFixture(namespace.Name, "browser-ingress")
		workspace.Spec.Access = kasmv1alpha1.WorkspaceAccess{
			Type:             kasmv1alpha1.AccessTypeIngress,
			Port:             6901,
			Hostname:         "browser-ingress.example.com",
			IngressClassName: "nginx",
			TLSSecretName:    "workspace-tls",
		}
		Expect(k8sClient.Create(ctx, workspace)).To(Succeed())

		reconcileWorkspace(ctx, reconciler, workspace)

		expectObjectExists(&networkingv1.Ingress{}, namespace.Name, workspace.Name)
	})

	It("projects Pod status without accumulating restart counts", func() {
		workspace := controllerFixture(namespace.Name, "browser-status")
		Expect(k8sClient.Create(ctx, workspace)).To(Succeed())
		reconcileWorkspace(ctx, reconciler, workspace)

		pod := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "browser-status-pod",
				Namespace: namespace.Name,
				Labels: map[string]string{
					"app.kubernetes.io/managed-by":  "kasm-manager",
					"kasm.wellspiking.ai/workspace": workspace.Name,
				},
			},
			Spec: corev1.PodSpec{
				NodeName: "node-a",
				Containers: []corev1.Container{{
					Name:  "kasm",
					Image: workspace.Spec.Image.Repository,
				}},
			},
		}
		Expect(k8sClient.Create(ctx, pod)).To(Succeed())
		pod.Status.Phase = corev1.PodRunning
		pod.Status.Conditions = []corev1.PodCondition{{
			Type:   corev1.PodReady,
			Status: corev1.ConditionTrue,
		}}
		pod.Status.ContainerStatuses = []corev1.ContainerStatus{{
			Name:         "kasm",
			RestartCount: 2,
		}}
		Expect(k8sClient.Status().Update(ctx, pod)).To(Succeed())

		reconcileWorkspace(ctx, reconciler, workspace)
		reconcileWorkspace(ctx, reconciler, workspace)

		current := &kasmv1alpha1.KasmWorkspace{}
		Expect(k8sClient.Get(
			ctx,
			types.NamespacedName{Namespace: namespace.Name, Name: workspace.Name},
			current,
		)).To(Succeed())
		Expect(current.Status.Phase).To(Equal(kasmv1alpha1.WorkspacePhaseRunning))
		Expect(current.Status.PodName).To(Equal(pod.Name))
		Expect(current.Status.NodeName).To(Equal("node-a"))
		Expect(current.Status.RestartCount).To(Equal(int32(2)))
		Expect(current.Status.NodePort).NotTo(BeZero())
	})

	It("marks an invalid workspace as failed", func() {
		workspace := controllerFixture(namespace.Name, "browser-invalid")
		workspace.Spec.Image.Repository = ""
		Expect(k8sClient.Create(ctx, workspace)).To(Succeed())

		_, err := reconciler.Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{
				Namespace: workspace.Namespace,
				Name:      workspace.Name,
			},
		})
		Expect(err).To(MatchError(ContainSubstring("image repository is required")))

		current := &kasmv1alpha1.KasmWorkspace{}
		Expect(k8sClient.Get(
			ctx,
			types.NamespacedName{Namespace: namespace.Name, Name: workspace.Name},
			current,
		)).To(Succeed())
		Expect(current.Status.Phase).To(Equal(kasmv1alpha1.WorkspacePhaseFailed))
		Expect(current.Status.LastError).To(ContainSubstring("image repository is required"))
	})

	It("supports workspaces without persistent storage", func() {
		workspace := controllerFixture(namespace.Name, "browser-ephemeral")
		workspace.Spec.Storage.Enabled = false
		Expect(k8sClient.Create(ctx, workspace)).To(Succeed())

		reconcileWorkspace(ctx, reconciler, workspace)

		err := k8sClient.Get(
			ctx,
			types.NamespacedName{Namespace: namespace.Name, Name: "browser-ephemeral-data"},
			&corev1.PersistentVolumeClaim{},
		)
		Expect(apierrors.IsNotFound(err)).To(BeTrue())

		deployment := &appsv1.Deployment{}
		Expect(k8sClient.Get(
			ctx,
			types.NamespacedName{Namespace: namespace.Name, Name: workspace.Name},
			deployment,
		)).To(Succeed())
		Expect(deployment.Spec.Template.Spec.Volumes).To(HaveLen(1))
		Expect(deployment.Spec.Template.Spec.Volumes[0].Name).To(Equal("shm"))
	})

	It("removes a managed Ingress after switching to NodePort", func() {
		workspace := controllerFixture(namespace.Name, "browser-network")
		workspace.Spec.Access = kasmv1alpha1.WorkspaceAccess{
			Type:             kasmv1alpha1.AccessTypeIngress,
			Port:             6901,
			Hostname:         "browser-network.example.com",
			IngressClassName: "nginx",
		}
		Expect(k8sClient.Create(ctx, workspace)).To(Succeed())
		reconcileWorkspace(ctx, reconciler, workspace)
		expectObjectExists(&networkingv1.Ingress{}, namespace.Name, workspace.Name)

		current := &kasmv1alpha1.KasmWorkspace{}
		key := types.NamespacedName{Namespace: namespace.Name, Name: workspace.Name}
		Expect(k8sClient.Get(ctx, key, current)).To(Succeed())
		current.Spec.Access = kasmv1alpha1.WorkspaceAccess{
			Type: kasmv1alpha1.AccessTypeNodePort,
			Port: 6901,
		}
		Expect(k8sClient.Update(ctx, current)).To(Succeed())
		reconcileWorkspace(ctx, reconciler, current)

		err := k8sClient.Get(ctx, key, &networkingv1.Ingress{})
		Expect(apierrors.IsNotFound(err)).To(BeTrue())
	})

	It("clears the allocated NodePort after switching to Ingress", func() {
		workspace := controllerFixture(namespace.Name, "browser-service-transition")
		Expect(k8sClient.Create(ctx, workspace)).To(Succeed())
		reconcileWorkspace(ctx, reconciler, workspace)

		key := types.NamespacedName{Namespace: namespace.Name, Name: workspace.Name}
		service := &corev1.Service{}
		Expect(k8sClient.Get(ctx, key, service)).To(Succeed())
		Expect(service.Spec.Ports[0].NodePort).NotTo(BeZero())

		current := &kasmv1alpha1.KasmWorkspace{}
		Expect(k8sClient.Get(ctx, key, current)).To(Succeed())
		current.Spec.Access = kasmv1alpha1.WorkspaceAccess{
			Type:             kasmv1alpha1.AccessTypeIngress,
			Port:             6901,
			Hostname:         "browser-service-transition.example.com",
			IngressClassName: "nginx",
		}
		Expect(k8sClient.Update(ctx, current)).To(Succeed())

		reconcileWorkspace(ctx, reconciler, current)

		Expect(k8sClient.Get(ctx, key, service)).To(Succeed())
		Expect(service.Spec.Type).To(Equal(corev1.ServiceTypeClusterIP))
		Expect(service.Spec.Ports[0].NodePort).To(BeZero())
	})
})

func reconcileWorkspace(
	ctx context.Context,
	reconciler *KasmWorkspaceReconciler,
	workspace *kasmv1alpha1.KasmWorkspace,
) {
	_, err := reconciler.Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{
			Namespace: workspace.Namespace,
			Name:      workspace.Name,
		},
	})
	Expect(err).NotTo(HaveOccurred())
}

func expectObjectExists(object client.Object, namespace, name string) {
	GinkgoHelper()
	Expect(k8sClient.Get(
		ctx,
		types.NamespacedName{Namespace: namespace, Name: name},
		object,
	)).To(Succeed())
}

func controllerFixture(namespace, name string) *kasmv1alpha1.KasmWorkspace {
	return &kasmv1alpha1.KasmWorkspace{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec: kasmv1alpha1.KasmWorkspaceSpec{
			Image: kasmv1alpha1.ImageSpec{
				Repository: "harbor.wellspiking.ai/hub/kasmweb/chromium@sha256:511af8e5f326e6eac84e7659a0bca831762d4f1a4effa3d60cd1d72ffe7a3af2",
				PullPolicy: corev1.PullIfNotPresent,
			},
			DesiredState: kasmv1alpha1.DesiredStateRunning,
			Resources: kasmv1alpha1.WorkspaceResources{
				CPURequest:    resource.MustParse("500m"),
				CPULimit:      resource.MustParse("2"),
				MemoryRequest: resource.MustParse("1Gi"),
				MemoryLimit:   resource.MustParse("4Gi"),
				GPU: kasmv1alpha1.GPUResources{
					ResourceName: "nvidia.com/gpu",
				},
			},
			Storage: kasmv1alpha1.WorkspaceStorage{
				Enabled:          true,
				StorageClassName: "ebs-ssd",
				Size:             resource.MustParse("20Gi"),
			},
			Access: kasmv1alpha1.WorkspaceAccess{
				Type: kasmv1alpha1.AccessTypeNodePort,
				Port: 6901,
			},
			HealthMode: kasmv1alpha1.HealthModeCompatible,
			PodOptions: kasmv1alpha1.WorkspacePodOptions{
				ShmSize:       resource.MustParse("1Gi"),
				HomeMountPath: "/home/kasm-user",
			},
		},
	}
}
