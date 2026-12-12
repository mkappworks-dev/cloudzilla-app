package router_test

// Registry and generic package paths after an organization rename. Requires TEST_DATABASE_DSN and skips otherwise.

import (
	"bytes"
	"context"
	"net/http"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type renamedOrg struct {
	ownerOrg
	oldName, newName string
	img              image
}

// renamedOrgImage pushes an image to each of the org's packages, then renames the org.
func (e *registryEnv) renamedOrgImage(t *testing.T) renamedOrg {
	t.Helper()
	org := e.newOrg(t)
	pub, priv := org.name+"/"+org.pubPackage, org.name+"/"+org.privPack
	auth := e.pushAuth(t, e.ownerPAT, pub, priv)
	img := e.pushBlobs(t, auth, pub, nil)
	if rr := e.putManifest(auth, pub, "v1", mtOCIManifest, img.manifest); rr.Code != http.StatusCreated {
		t.Fatalf("push pub manifest: %d %s", rr.Code, rr.Body)
	}
	pimg := e.pushBlobs(t, auth, priv, nil)
	if rr := e.putManifest(auth, priv, "v1", mtOCIManifest, pimg.manifest); rr.Code != http.StatusCreated {
		t.Fatalf("push priv manifest: %d %s", rr.Code, rr.Body)
	}
	e.uploadGeneric(t, org.pubRepo, "tool")

	o, err := e.svc.Org.Get(context.Background(), org.name)
	if err != nil {
		t.Fatal(err)
	}
	r := renamedOrg{ownerOrg: org, oldName: org.name, newName: "renamed_" + testutil.UniqueSuffix(t), img: img}
	if err := e.svc.Org.RenameOrg(context.Background(), o, e.ownerID, r.newName); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRegistryOwnerAlias_PullByOldAndNewName(t *testing.T) {
	e := newRegistryEnv(t, withGenericFiles)
	o := e.renamedOrgImage(t)
	for _, owner := range []string{o.oldName, o.newName} {
		t.Run(owner, func(t *testing.T) {
			name := owner + "/" + o.pubPackage
			auth := e.bearer(t, e.ownerPAT, "repository:"+name+":pull")
			m := e.req(http.MethodGet, "/v2/"+name+"/manifests/v1", auth, nil)
			if m.Code != http.StatusOK || !bytes.Equal(m.Body.Bytes(), o.img.manifest) {
				t.Fatalf("manifest by %s = %d, want 200 with the pushed bytes", owner, m.Code)
			}
			b := e.req(http.MethodGet, "/v2/"+name+"/blobs/"+digestOf(o.img.layer), auth, nil)
			if b.Code != http.StatusOK || !bytes.Equal(b.Body.Bytes(), o.img.layer) {
				t.Fatalf("blob by %s = %d, want 200 with the layer", owner, b.Code)
			}
		})
	}
}

func TestRegistryOwnerAlias_PrivateImageStillNeedsAuthUnderTheOldName(t *testing.T) {
	e := newRegistryEnv(t, withGenericFiles)
	o := e.renamedOrgImage(t)
	name := o.oldName + "/" + o.privPack

	if rr := e.token("", "repository:"+name+":pull"); rr.Code != http.StatusUnauthorized {
		t.Errorf("anonymous token for a private image under the old name = %d, want 401", rr.Code)
	}
	stranger := e.token(e.strangerPAT, "repository:"+name+":pull")
	if got := actionsFor(t, stranger, name); len(got) != 0 {
		t.Errorf("stranger granted %v on a private image under the old name", got)
	}
	auth := e.bearer(t, e.ownerPAT, "repository:"+name+":pull")
	if rr := e.req(http.MethodGet, "/v2/"+name+"/manifests/v1", auth, nil); rr.Code != http.StatusOK {
		t.Errorf("owner manifest pull under the old name = %d, want 200", rr.Code)
	}
}

func TestRegistryOwnerAlias_PushUnderTheOldNameLandsInTheRenamedOwner(t *testing.T) {
	e := newRegistryEnv(t, withGenericFiles)
	o := e.renamedOrgImage(t)
	name := o.oldName + "/" + o.pubPackage
	auth := e.pushAuth(t, e.ownerPAT, name)
	img := e.pushBlobs(t, auth, name, nil)
	if rr := e.putManifest(auth, name, "v2", mtOCIManifest, img.manifest); rr.Code != http.StatusCreated {
		t.Fatalf("push under the old name = %d %s", rr.Code, rr.Body)
	}
	newAuth := e.bearer(t, "", "repository:"+o.newName+"/"+o.pubPackage+":pull")
	if rr := e.req(http.MethodGet, "/v2/"+o.newName+"/"+o.pubPackage+"/manifests/v2", newAuth, nil); rr.Code != http.StatusOK {
		t.Errorf("pull by the new name of an image pushed under the old = %d, want 200", rr.Code)
	}
}

func TestRegistryOwnerAlias_ANewOwnerOfTheOldNameWins(t *testing.T) {
	e := newRegistryEnv(t, withGenericFiles)
	o := e.renamedOrgImage(t)
	id := testutil.SeedUser(t, e.db, testutil.UniqueSuffix(t))
	testutil.Exec(t, e.db, `UPDATE users SET username = $1 WHERE id = $2`, o.oldName, id)

	name := o.oldName + "/" + o.pubPackage
	if rr := e.token("", "repository:"+name+":pull"); rr.Code != http.StatusUnauthorized {
		t.Errorf("anonymous token under a name a user now holds = %d, want 401 (the live owner has no such image)", rr.Code)
	}
	auth := e.bearer(t, e.ownerPAT, "repository:"+name+":pull")
	if rr := e.req(http.MethodGet, "/v2/"+name+"/manifests/v1", auth, nil); rr.Code == http.StatusOK {
		t.Errorf("pull under a name a user now holds = %d, want a refusal", rr.Code)
	}
}

func TestRegistryOwnerAlias_GenericFileByOldAndNewName(t *testing.T) {
	e := newGenericEnv(t, 1<<20, 0)
	o := e.renamedOrgImage(t)
	file := "/packages/generic/tool/1.0.0/a.bin"

	if rr := e.get("/"+o.newName+"/"+o.pubRepo.Name+file, "", false); rr.Code != http.StatusOK || rr.Body.String() != "abc" {
		t.Fatalf("download by the new name = %d %q, want 200 abc", rr.Code, rr.Body)
	}
	rr := e.get("/"+o.oldName+"/"+o.pubRepo.Name+file, "", false)
	if rr.Code != http.StatusMovedPermanently || rr.Header().Get("Location") != "/"+o.newName+"/"+o.pubRepo.Name+file {
		t.Errorf("download by the old name = %d Location %q, want 301 to the new path", rr.Code, rr.Header().Get("Location"))
	}
	up := e.put("/api/repos/"+o.oldName+"/"+o.pubRepo.Name+file, e.ownerPAT, true, []byte("x"))
	if up.Code != http.StatusPermanentRedirect {
		t.Errorf("upload by the old name = %d, want 308 to the new path", up.Code)
	}
}
