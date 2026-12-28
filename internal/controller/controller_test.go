package controller

import (
	core "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"testing"
)

func TestPublish(t *testing.T) {
	ctx := t.Context()
	mr := resource(group+"/v1alpha1", "Cluster")
	mr.SetNamespace("test")
	mr.SetName("db")
	mr.SetUID("managed")
	n := resource("postgresql.cnpg.io/v1", "Cluster")
	n.SetName("db")
	n.SetUID("native")
	src := &core.Secret{ObjectMeta: metav1.ObjectMeta{Name: "db-app", Namespace: "test"}, Data: map[string][]byte{}}
	for _, key := range []string{"username", "password", "port", "host", "dbname", "unrelated"} {
		src.Data[key] = []byte(key)
	}
	r := reconciler{Client: fake.NewClientBuilder().WithObjects(src).Build()}
	if r.publish(ctx, mr, n, "output") == nil {
		t.Fatal("unowned source accepted")
	}
	src.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(n, n.GroupVersionKind())}
	if err := r.Update(ctx, src); err != nil {
		t.Fatal(err)
	}
	for _, pass := range []string{"first", "rotated"} {
		src.Data["password"] = []byte(pass)
		if err := r.Update(ctx, src); err != nil {
			t.Fatal(err)
		}
		if err := r.publish(ctx, mr, n, "output"); err != nil {
			t.Fatal(err)
		}
		dst := &core.Secret{}
		if err := r.Get(ctx, client.ObjectKey{Name: "output", Namespace: "test"}, dst); err != nil {
			t.Fatal(err)
		}
		if string(dst.Data["password"]) != pass || string(dst.Data["dbName"]) != "dbname" || string(dst.Data["endpoint"]) != "host" || dst.Data["unrelated"] != nil {
			t.Fatal("unexpected published data")
		}
	}
	mr.SetUID("different")
	if r.publish(ctx, mr, n, "output") == nil {
		t.Fatal("overwrote another owner's Secret")
	}
}

func TestOwnership(t *testing.T) {
	ctx := t.Context()
	mr := resource(group+"/v1alpha1", "Cluster")
	mr.SetName("orders")
	mr.SetNamespace("test")
	mr.SetUID("ours")
	mr.Object["spec"] = map[string]any{"forProvider": map[string]any{"instances": int64(1)}, "deletionPolicy": "Delete"}
	n := resource("postgresql.cnpg.io/v1", "Cluster")
	n.SetName("orders")
	n.SetNamespace("test")
	n.SetUID("existing")
	r := reconciler{Client: fake.NewClientBuilder().WithObjects(n).Build()}
	if _, err := r.sync(ctx, mr, n, false, false); err == nil {
		t.Fatal("accepted unrelated cluster")
	}
	if _, err := r.sync(ctx, mr, n, false, true); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(n), n); err != nil {
		t.Fatal("deleted unrelated cluster")
	}
	if available(n) {
		t.Fatal("reported readiness before CNPG")
	}
	n.Object["status"] = map[string]any{"conditions": []any{map[string]any{"type": "Ready", "status": "True"}}}
	if !available(n) {
		t.Fatal("did not detect readiness")
	}
}
