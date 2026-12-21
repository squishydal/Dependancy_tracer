Five Go modules for trying `trace_depend`.

web -> api, core
api -> core, util
core -> util

lonely requires only external packages, so no project links to it
and it links to no project.

	trace_depend html testdata/shop > shop.html
