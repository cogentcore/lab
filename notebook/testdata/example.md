# Sine waves

A sine wave $y = \sin(2 \pi f x)$ of frequency $f$. Its data is in the `sine` directory of the data of the notebook, in tensorfs.

```Goal
##
mkdir sine
cd sine
x := linspace(0., 1., 100, true)
y := sin(2 * pi * 3 * x)
fmt.Println("points:", x.Len())
```

```Goal
plt := lab.NewPlot(b)
plots.NewLine(plt, plot.Data{plot.X: x, plot.Y: y})
```

The plot uses the `x` and `y` of the cell before it.
