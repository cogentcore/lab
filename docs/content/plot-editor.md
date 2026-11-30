+++
Categories = ["Plot"]
+++

A **plot editor** allows you to create data plots that users can customize interactively.

Here is a simple plot editor:

```Goal
dt := table.New("Data")
values := tensor.NewFloat32FromValues(1, 2.5, 7)
plot.SetStyler(values, func(s *plot.Style) {
    s.On = true
})
errors.Log(dt.AddColumn("Values", values.AsValues()))
moreValues := tensor.NewFloat32FromValues(5, 3, 2)
errors.Log(dt.AddColumn("More values", moreValues.AsValues()))
plotcore.NewEditorWithBar(b, plotcore.InlineBar).SetTable(dt)
```

The columns of the plot editor take the colors of the `spaced` palette, which has distinct colors for any number of columns, unless the plot styles of the table set a palette; the palette can be chosen in the **Style** dialog.

The **Stats** menu of the plot editor makes statistical plots of its data in a new plot: the mean and error of columns, a histogram, a box plot, or a violin plot (see [[plot stats]]).
