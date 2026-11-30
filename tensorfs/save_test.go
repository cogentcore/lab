// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package tensorfs

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"cogentcore.org/lab/tensor"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPersist tests the persist flag of values and directories, which is
// inherited by everything in a directory, and the Persist command.
func TestPersist(t *testing.T) {
	root := useRoot(t)
	a := root.Dir("a")
	x := a.Float64("x", 3)
	b := a.Dir("b")
	y := b.Float64("y", 2)
	_ = x
	_ = y
	assert.False(t, a.Node("x").IsPersistent())
	b.SetPersist(true)
	assert.True(t, b.Node("y").IsPersistent(), "inherited from b")
	assert.False(t, a.Node("x").IsPersistent())
	assert.False(t, a.IsPersistent())
	assert.True(t, a.hasPersistent())

	require.NoError(t, Chdir("a"))
	require.NoError(t, Persist("x"))
	assert.True(t, a.Node("x").IsPersistent())
	assert.Error(t, Persist("nope"))
	require.NoError(t, Persist(""))
	assert.True(t, a.IsPersistent(), "the current directory")
}

// TestSaveLoadDir tests saving the persistent values of a directory into a
// data directory of .tsv files, and loading them back: the types, shapes,
// values and structure, values with different numbers of rows, and that
// the values that are not persistent are not saved.
func TestSaveLoadDir(t *testing.T) {
	root, _ := NewDir("root")
	nb := root.Dir("nb")
	jobs := nb.Dir("jobs")
	run := jobs.Dir("job1").Dir("train_run")
	third := 1.0
	third /= 3 // not a constant, so it has all of the digits of a float64
	tensorfsSet(run, "In67", tensor.NewFloat64FromValues(0.5, third))
	tensorfsSet(run, "Run", tensor.NewIntFromValues(0, 1))
	tensorfsSet(run, "RunName", tensor.NewStringFromValues("r0", "r 1"))
	tensorfsSet(jobs.Dir("job1"), "JobLabel", tensor.NewStringScalar("pfail .4"))
	jobs.SetPersist(true)

	fig := nb.Dir("choice")
	m := tensor.NewFloat32(2, 3)
	for i := range 6 {
		m.SetFloat1D(float64(i)/4, i)
	}
	tensorfsSet(fig, "Runs", m)
	tensorfsSet(fig, "Mean", tensor.NewFloat64FromValues(1, 2))
	tensorfsSet(fig, "Ok", tensor.NewBoolFromValues(true, false, true))
	fig.Node("Runs").SetPersist(true)
	fig.Node("Ok").SetPersist(true)
	tensorfsSet(nb, "tmp", tensor.NewFloat64FromValues(9)) // not persistent
	nb.Dir("empty").Float64("z", 1)                        // not persistent

	data := filepath.Join(t.TempDir(), "data")
	require.NoError(t, os.MkdirAll(filepath.Join(data, "stale"), 0750))
	require.NoError(t, nb.SaveDir(data, nil))
	assert.FileExists(t, filepath.Join(data, "jobs", "job1", "train_run", "values.tsv"))
	assert.FileExists(t, filepath.Join(data, "jobs", "job1", "values.tsv"))
	assert.FileExists(t, filepath.Join(data, "choice", "values_2.tsv"), "Runs, 2 rows")
	assert.FileExists(t, filepath.Join(data, "choice", "values_3.tsv"), "Ok, 3 rows")
	assert.NoFileExists(t, filepath.Join(data, "values.tsv"), "tmp is not persistent")
	assert.NoDirExists(t, filepath.Join(data, "empty"))
	assert.NoDirExists(t, filepath.Join(data, "stale"), "the directory is replaced")
	assert.NoDirExists(t, data+".saving")

	root2, _ := NewDir("root")
	nb2 := root2.Dir("nb")
	require.NoError(t, nb2.LoadDir(data))
	run2 := nb2.Dir("jobs").Dir("job1").Dir("train_run")
	in67 := run2.Value("In67")
	assert.Equal(t, reflect.Float64, in67.DataType())
	assert.Equal(t, third, in67.Float1D(1), "full precision")
	assert.Equal(t, reflect.Int, run2.Value("Run").DataType())
	assert.Equal(t, "r 1", run2.Value("RunName").String1D(1))
	assert.Equal(t, "pfail .4", nb2.Dir("jobs").Dir("job1").Value("JobLabel").String1D(0))
	runs := nb2.Dir("choice").Value("Runs")
	assert.Equal(t, []int{2, 3}, runs.ShapeSizes())
	assert.Equal(t, reflect.Float32, runs.DataType())
	assert.Equal(t, 1.25, runs.Float1D(5))
	assert.Equal(t, reflect.Bool, nb2.Dir("choice").Value("Ok").DataType())
	assert.Nil(t, nb2.Dir("choice").Node("Mean"))
	assert.Nil(t, nb2.Node("tmp"))
	assert.True(t, run2.Node("In67").IsPersistent(), "loaded values are persistent")

	// saving the loaded data again gives the same files
	data2 := filepath.Join(t.TempDir(), "data")
	require.NoError(t, nb2.SaveDir(data2, nil))
	for _, f := range []string{"jobs/job1/train_run/values.tsv", "choice/values_2.tsv", "choice/values_3.tsv"} {
		b1, err := os.ReadFile(filepath.Join(data, f))
		require.NoError(t, err)
		b2, err := os.ReadFile(filepath.Join(data2, f))
		require.NoError(t, err)
		assert.Equal(t, string(b1), string(b2), f)
	}
}

// tensorfsSet sets the given tensor as the value of the given name in dir.
func tensorfsSet(dir *Node, name string, tsr tensor.Tensor) {
	SetTensor(dir, tsr, name)
}
