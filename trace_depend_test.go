package trace_depend

import (
	"io/ioutil"
	"os"
	"os/user"
	fp "path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func setUp() string {
	tdir := fp.Join(os.TempDir(), "trace_depend", "testdata")
	os.MkdirAll(tdir, 0755)
	return tdir
}

func tearDown(tdir string) {
	os.RemoveAll(tdir)
}

// TestNewDummy tests struct initialization.
func TestNewDummy(t *testing.T) {
	dummy := NewDummy("hello world")
	assert.Equal(t, dummy.Path, "hello world")
}

// TestIO tests various IO scenarios.
func TestIO(t *testing.T) {
	tdir := setUp()
	defer tearDown(tdir)

	udata, _ := user.Current()
	if udata.Uid == "0" {
		return
	}

	foodir := fp.Join(tdir, "foo")
	os.Mkdir(foodir, 0755)
	foofile := fp.Join(foodir, "baz.log")

	err := ioutil.WriteFile(foofile, []byte("quux"), 0644)
	assert.Equal(t, err, nil)

	os.Chmod(foodir, 0055)
	err = ioutil.WriteFile(foofile, []byte("quux"), 0644)
	assert.NotEqual(t, err, nil)

	os.Chmod(foodir, 0755)
}
