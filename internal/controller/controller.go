// Package controller maps Crossplane objects to same-namespace CNPG resources.
package controller

import (
	"context"
	"errors"
	"fmt"
	"time"

	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

const (
	group     = "postgresql.cnpg.zoe-tek.io"
	owner     = group + "/owner-uid"
	finalizer = group + "/cleanup"
)

type object = u.Unstructured

func resource(api, kind string) *object {
	o := &object{}
	o.SetAPIVersion(api)
	o.SetKind(kind)
	return o
}

type reconciler struct {
	client.Client
	kind string
}

func Setup(m ctrl.Manager) error {
	// Direct reads avoid caching all tenant Secrets and optional CNPG APIs.
	c, err := client.New(m.GetConfig(), client.Options{Scheme: m.GetScheme(), Mapper: m.GetRESTMapper()})
	if err != nil {
		return err
	}
	for _, kind := range []string{"Cluster", "ScheduledBackup", "Backup", "Database", "DatabaseRole", "Pooler", "Publication", "Subscription", "ImageCatalog", "ClusterImageCatalog", "ObjectStore", "FailoverQuorum"} {
		if err := ctrl.NewControllerManagedBy(m).For(resource(group+"/v1alpha1", kind)).Complete(&reconciler{c, kind}); err != nil {
			return err
		}
	}
	return nil
}

func (r *reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	mr := resource(group+"/v1alpha1", r.kind)
	if err := r.Get(ctx, req.NamespacedName, mr); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if mr.GetAnnotations()["crossplane.io/paused"] == "true" {
		return ctrl.Result{}, nil
	}
	api := "postgresql.cnpg.io/v1"
	if r.kind == "ObjectStore" {
		api = "barmancloud.cnpg.io/v1"
	}
	native := resource(api, r.kind)
	native.SetName(mr.GetName())
	native.SetNamespace(mr.GetNamespace())
	deleting := !mr.GetDeletionTimestamp().IsZero()
	observe := r.kind == "FailoverQuorum" || field(mr, "spec", "mode") == "Observe"
	if deleting && !controllerutil.ContainsFinalizer(mr, finalizer) {
		return ctrl.Result{}, nil
	}
	if !observe && !deleting && controllerutil.AddFinalizer(mr, finalizer) {
		return ctrl.Result{Requeue: true}, r.Update(ctx, mr)
	}
	ready, err := r.sync(ctx, mr, native, observe, deleting)
	if deleting {
		if err != nil {
			return ctrl.Result{}, err
		}
		if !ready {
			return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
		}
		controllerutil.RemoveFinalizer(mr, finalizer)
		return ctrl.Result{}, r.Update(ctx, mr)
	}
	before := mr.DeepCopy()
	// Never reflect the desired spec or Secret data into provider status.
	if status, ok, _ := u.NestedMap(native.Object, "status"); ok && (observe || native.GetAnnotations()[owner] == string(mr.GetUID())) {
		delete(status, "demotionToken")
		delete(status, "lastPromotionToken")
		delete(status, "password")
		delete(status, "commandOutput")
		delete(status, "commandError")
		_ = u.SetNestedMap(mr.Object, status, "status", "atProvider")
	} else {
		u.RemoveNestedField(mr.Object, "status", "atProvider")
	}
	var conditions []metav1.Condition
	old, _, _ := u.NestedSlice(mr.Object, "status", "conditions")
	for _, v := range old {
		var condition metav1.Condition
		if runtime.DefaultUnstructuredConverter.FromUnstructured(v.(map[string]any), &condition) == nil {
			conditions = append(conditions, condition)
		}
	}
	for typ, ok := range map[string]bool{"Synced": err == nil, "Ready": ready && err == nil} {
		cond := metav1.Condition{Type: typ, ObservedGeneration: mr.GetGeneration(), Status: "False", Reason: "Waiting"}
		if ok {
			cond.Status = "True"
			cond.Reason = "Available"
		} else if err != nil {
			cond.Reason = "ReconcileError"
			cond.Message = "Check provider logs and native resource conditions"
		}
		meta.SetStatusCondition(&conditions, cond)
	}
	list := []any{}
	for _, c := range conditions {
		v, _ := runtime.DefaultUnstructuredConverter.ToUnstructured(&c)
		list = append(list, v)
	}
	_ = u.SetNestedSlice(mr.Object, list, "status", "conditions")
	if e := r.Status().Patch(ctx, mr, client.MergeFrom(before)); e != nil {
		return ctrl.Result{}, e
	}
	return ctrl.Result{RequeueAfter: 30 * time.Second}, err
}

func field(o *object, path ...string) string { s, _, _ := u.NestedString(o.Object, path...); return s }

func (r *reconciler) sync(ctx context.Context, mr, n *object, observe, deleting bool) (bool, error) {
	key := client.ObjectKeyFromObject(n)
	err := r.Get(ctx, key, n)
	missing := apierrors.IsNotFound(err)
	if err != nil && !missing {
		return false, err
	}
	if deleting {
		if observe || missing || field(mr, "spec", "deletionPolicy") != "Delete" || n.GetAnnotations()[owner] != string(mr.GetUID()) {
			return true, nil
		}
		uid := n.GetUID()
		return false, client.IgnoreNotFound(r.Delete(ctx, n, client.Preconditions{UID: &uid}))
	}
	if !observe {
		spec, ok, _ := u.NestedMap(mr.Object, "spec", "forProvider")
		if !ok {
			return false, errors.New("missing forProvider")
		}
		if missing {
			n.SetAnnotations(map[string]string{owner: string(mr.GetUID())})
			n.Object["spec"] = spec
			return false, r.Create(ctx, n, client.FieldOwner("provider-cnpg"))
		}
		if n.GetAnnotations()[owner] != string(mr.GetUID()) {
			return false, fmt.Errorf("%s %s is not owned by this managed resource", n.GetKind(), key)
		}
		if n.GetDeletionTimestamp() != nil {
			return false, nil
		}
		desired := resource(n.GetAPIVersion(), n.GetKind())
		desired.SetName(key.Name)
		desired.SetNamespace(key.Namespace)
		desired.SetUID(n.GetUID())
		desired.SetAnnotations(map[string]string{owner: string(mr.GetUID())})
		desired.Object["spec"] = spec
		if err := r.Patch(ctx, desired, client.Apply, client.FieldOwner("provider-cnpg")); err != nil {
			return false, err
		}
		*n = *desired
		if n.GetKind() == "Cluster" {
			if name := field(mr, "spec", "writeConnectionSecretToRef", "name"); name != "" {
				if err := r.publish(ctx, mr, n, name); err != nil {
					return false, err
				}
			}
		}
	}
	if missing {
		return false, nil
	}
	return available(n), nil
}

func available(n *object) bool {
	switch n.GetKind() {
	case "Cluster":
		cs, _, _ := u.NestedSlice(n.Object, "status", "conditions")
		for _, c := range cs {
			m, _ := c.(map[string]any)
			if m["type"] == "Ready" {
				return m["status"] == "True"
			}
		}
		return false
	case "Backup":
		return field(n, "status", "phase") == "completed"
	case "ScheduledBackup":
		return field(n, "status", "error") == ""
	case "Database", "DatabaseRole", "Publication", "Subscription":
		applied, _, _ := u.NestedBool(n.Object, "status", "applied")
		generation, found, _ := u.NestedInt64(n.Object, "status", "observedGeneration")
		return applied && (!found || generation == n.GetGeneration())
	case "Pooler":
		have, _, _ := u.NestedInt64(n.Object, "status", "instances")
		want, _, _ := u.NestedInt64(n.Object, "spec", "instances")
		return have > 0 && have == want
	}
	return true
}

func (r *reconciler) publish(ctx context.Context, mr, n *object, name string) error {
	ns := mr.GetNamespace()
	src := &core.Secret{}
	if err := r.Get(ctx, client.ObjectKey{Namespace: ns, Name: n.GetName() + "-app"}, src); err != nil {
		return err
	}
	if !metav1.IsControlledBy(src, n) {
		return errors.New("application Secret is not controlled by the target cluster")
	}
	data := map[string][]byte{}
	for dst, key := range map[string]string{"username": "username", "password": "password", "endpoint": "host", "port": "port", "dbName": "dbname", "host": "host", "dbname": "dbname", "uri": "uri", "jdbc-uri": "jdbc-uri"} {
		if v := src.Data[key]; len(v) > 0 {
			data[dst] = v
		}
	}
	for _, key := range []string{"username", "password", "endpoint", "port", "dbName"} {
		if len(data[key]) == 0 {
			return fmt.Errorf("missing connection field %s", key)
		}
	}
	data["readerEndpoint"] = []byte(n.GetName() + "-ro." + ns + ".svc")
	dst := &core.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}}
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, dst, func() error {
		if dst.ResourceVersion != "" && !metav1.IsControlledBy(dst, mr) {
			return errors.New("destination Secret already exists with another owner")
		}
		dst.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(mr, schema.GroupVersionKind{Group: group, Version: "v1alpha1", Kind: "Cluster"})}
		dst.Type = core.SecretTypeOpaque
		dst.Data = data
		return nil
	})
	return err
}
