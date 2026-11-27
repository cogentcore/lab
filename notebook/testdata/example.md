<!-- cell: Sine waves -->

# Sine waves

A sine wave $y = \sin(2 \pi f x)$ of frequency $f$.

<!-- cell: Data; level 1 -->

```Goal
# x := linspace(0., 1., 100, true)
# y := sin(2 * pi * 3 * x)
fmt.Println("points:", x.Len())
```

<!-- cell: Plot; level 1 -->

```Goal
plt := lab.NewPlot(b)
plots.NewLine(plt, plot.Data{plot.X: x, plot.Y: y})
```

<!-- cell: Notes -->

The plot uses the `x` and `y` of the cell before it.
