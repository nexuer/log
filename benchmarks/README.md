# Benchmarks

Cross-library benchmarks comparing `github.com/nexuer/log` against `zap`, `zerolog`, `phuslu/log`, `log/slog`, and `logrus`.

## Run

```sh
# Full suite (~35s)
go test -run '^$' -bench=. -benchmem -benchtime=200ms -count=1

# JSON encoding & WritePath only
go test -run '^$' -bench='^BenchmarkComparison(EncodeOnly|WritePath)$' -benchmem

# Native Text / Console comparison
go test -run '^$' -bench='^BenchmarkComparisonTextEncodeOnly$' -benchmem

# Drop-in log/slog handler comparison
go test -run '^$' -bench='^BenchmarkSlogHandlers$' -benchmem
```

## Suites

- **`BenchmarkComparisonEncodeOnly`**: JSON encoding to `io.Discard` (disabled level, static message, 10 accumulated fields, 10 call-site fields).
- **`BenchmarkComparisonWritePath`**: JSON encoding through a real no-op `io.Writer` (static message, 3 structured fields). Nexuer, `slog`, and `logrus` retain their internal writer mutex.
- **`BenchmarkComparisonTextEncodeOnly`**: Native Text / Console formatters (static message, 3 structured fields).
- **`BenchmarkComparisonSlogFeatures`**: `WithGroup` and `slog.Attr` encoding.
- **`BenchmarkSlogHandlers`**: Fair `slog.Handler` replacement (`slog.New(log.NewSlogHandler(...))` vs stdlib `log/slog`) behind the same no-op writer.

## Full Result

```text
goos: darwin
goarch: arm64
pkg: github.com/nexuer/log/benchmarks
cpu: Apple M1 Pro
BenchmarkComparisonTextEncodeOnly/Message/Serial/Nexuer-10         	  502634	       425.8 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonTextEncodeOnly/Message/Serial/Zap-10            	  851302	       288.7 ns/op	      24 B/op	       2 allocs/op
BenchmarkComparisonTextEncodeOnly/Message/Serial/Zerolog-10        	   97244	      2454 ns/op	    1548 B/op	      28 allocs/op
BenchmarkComparisonTextEncodeOnly/Message/Serial/Phuslu-10         	  509458	       491.2 ns/op	     848 B/op	       2 allocs/op
BenchmarkComparisonTextEncodeOnly/Message/Serial/Slog-10           	  330973	       708.7 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonTextEncodeOnly/Message/Serial/Logrus-10         	  252002	       894.5 ns/op	     352 B/op	       9 allocs/op
BenchmarkComparisonTextEncodeOnly/Message/Parallel/Nexuer-10       	 2893250	        84.17 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonTextEncodeOnly/Message/Parallel/Zap-10          	 2327361	       114.6 ns/op	      24 B/op	       2 allocs/op
BenchmarkComparisonTextEncodeOnly/Message/Parallel/Zerolog-10      	  251697	      1033 ns/op	    1559 B/op	      28 allocs/op
BenchmarkComparisonTextEncodeOnly/Message/Parallel/Phuslu-10       	  650325	       365.9 ns/op	     849 B/op	       2 allocs/op
BenchmarkComparisonTextEncodeOnly/Message/Parallel/Slog-10         	  936645	       253.3 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonTextEncodeOnly/Message/Parallel/Logrus-10       	  269437	       778.5 ns/op	     352 B/op	       9 allocs/op
BenchmarkComparisonTextEncodeOnly/ShortFields/Serial/Nexuer-10     	  421980	       675.0 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonTextEncodeOnly/ShortFields/Serial/Zap-10        	  561058	       388.8 ns/op	      24 B/op	       2 allocs/op
BenchmarkComparisonTextEncodeOnly/ShortFields/Serial/Zerolog-10    	   53607	      4554 ns/op	    2497 B/op	      61 allocs/op
BenchmarkComparisonTextEncodeOnly/ShortFields/Serial/Phuslu-10     	  486835	       627.9 ns/op	     848 B/op	       2 allocs/op
BenchmarkComparisonTextEncodeOnly/ShortFields/Serial/Slog-10       	  256922	       914.5 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonTextEncodeOnly/ShortFields/Serial/Logrus-10     	   20564	     10910 ns/op	    4785 B/op	      80 allocs/op
BenchmarkComparisonTextEncodeOnly/ShortFields/Parallel/Nexuer-10   	 2391194	       108.4 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonTextEncodeOnly/ShortFields/Parallel/Zap-10      	 1765537	       142.9 ns/op	      24 B/op	       2 allocs/op
BenchmarkComparisonTextEncodeOnly/ShortFields/Parallel/Zerolog-10  	  109129	      1950 ns/op	    2514 B/op	      61 allocs/op
BenchmarkComparisonTextEncodeOnly/ShortFields/Parallel/Phuslu-10   	  717372	       373.4 ns/op	     849 B/op	       2 allocs/op
BenchmarkComparisonTextEncodeOnly/ShortFields/Parallel/Slog-10     	  807072	       258.6 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonTextEncodeOnly/ShortFields/Parallel/Logrus-10   	   65293	      3683 ns/op	    4801 B/op	      80 allocs/op
BenchmarkComparisonSlogFeatures/WithGroup/Serial/SlogJSON-10       	  407796	       595.8 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonSlogFeatures/WithGroup/Serial/PhusluSlogJSON-10 	  741063	       323.1 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonSlogFeatures/WithGroup/Serial/NexuerJSON-10     	  859483	       278.2 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonSlogFeatures/WithGroup/Parallel/SlogJSON-10     	  945160	       255.1 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonSlogFeatures/WithGroup/Parallel/PhusluSlogJSON-10         	 4394634	        56.74 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonSlogFeatures/WithGroup/Parallel/NexuerJSON-10             	 4840250	        47.12 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonSlogFeatures/Attrs/Serial/SlogJSON/LogAttrs-10            	  427134	       586.7 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonSlogFeatures/Attrs/Serial/PhusluSlogJSON/LogAttrs-10      	  762620	       319.5 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonSlogFeatures/Attrs/Serial/NexuerJSON/Infow-10             	  777789	       308.5 ns/op	      96 B/op	       2 allocs/op
BenchmarkComparisonSlogFeatures/Attrs/Parallel/SlogJSON/LogAttrs-10          	  969859	       234.3 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonSlogFeatures/Attrs/Parallel/PhusluSlogJSON/LogAttrs-10    	 4493679	        47.33 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonSlogFeatures/Attrs/Parallel/NexuerJSON/Infow-10           	 2545112	       101.7 ns/op	      96 B/op	       2 allocs/op
BenchmarkComparisonEncodeOnly/Disabled/Serial/Nexuer-10                      	57493635	         4.327 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Disabled/Serial/Zap-10                         	 6602217	        35.70 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Disabled/Serial/ZapSugared-10                  	 7946284	        30.33 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Disabled/Serial/Zerolog-10                     	72619992	         3.358 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Disabled/Serial/Phuslu-10                      	80082324	         2.987 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Disabled/Serial/Slog-10                        	42888091	         5.784 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Disabled/Serial/Logrus-10                      	17159505	        15.00 ns/op	      16 B/op	       1 allocs/op
BenchmarkComparisonEncodeOnly/Disabled/Parallel/Nexuer-10                    	339156100	         0.6518 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Disabled/Parallel/Zap-10                       	40473027	         5.002 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Disabled/Parallel/ZapSugared-10                	61217992	         4.711 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Disabled/Parallel/Zerolog-10                   	386114101	         0.5630 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Disabled/Parallel/Phuslu-10                    	504322198	         0.4641 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Disabled/Parallel/Slog-10                      	278774379	         0.8780 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Disabled/Parallel/Logrus-10                    	40997320	         7.419 ns/op	      16 B/op	       1 allocs/op
BenchmarkComparisonEncodeOnly/Message/Serial/Nexuer-10                       	 1213748	       189.9 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Message/Serial/Zap-10                          	  869289	       274.9 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Message/Serial/ZapSugared-10                   	  806564	       304.5 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Message/Serial/StdlibLog-10                    	15667627	        14.32 ns/op	      16 B/op	       1 allocs/op
BenchmarkComparisonEncodeOnly/Message/Serial/Zerolog-10                      	 1589112	       153.5 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Message/Serial/Phuslu-10                       	 3172370	        77.02 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Message/Serial/Slog-10                         	  519765	       452.6 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Message/Serial/Logrus-10                       	  202519	      1188 ns/op	     777 B/op	      19 allocs/op
BenchmarkComparisonEncodeOnly/Message/Parallel/Nexuer-10                     	 7799085	        37.58 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Message/Parallel/Zap-10                        	 4954036	        56.85 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Message/Parallel/ZapSugared-10                 	 4648831	        51.78 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Message/Parallel/StdlibLog-10                  	39661226	         7.069 ns/op	      16 B/op	       1 allocs/op
BenchmarkComparisonEncodeOnly/Message/Parallel/Zerolog-10                    	11469327	        22.55 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Message/Parallel/Phuslu-10                     	15015289	        19.26 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Message/Parallel/Slog-10                       	 1000000	       231.5 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/Message/Parallel/Logrus-10                     	  276021	       912.8 ns/op	     779 B/op	      19 allocs/op
BenchmarkComparisonEncodeOnly/AccumulatedFields/Serial/Nexuer-10             	 1000000	       219.8 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/AccumulatedFields/Serial/Zap-10                	  743906	       305.6 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/AccumulatedFields/Serial/ZapSugared-10         	  646239	       330.8 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/AccumulatedFields/Serial/Zerolog-10            	 1425614	       181.1 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/AccumulatedFields/Serial/Phuslu-10             	 2426421	        98.83 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/AccumulatedFields/Serial/Slog-10               	  477571	       490.4 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/AccumulatedFields/Serial/Logrus-10             	   32733	      7858 ns/op	    2188 B/op	      53 allocs/op
BenchmarkComparisonEncodeOnly/AccumulatedFields/Parallel/Nexuer-10           	 4650398	        48.17 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/AccumulatedFields/Parallel/Zap-10              	 4576728	        48.02 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/AccumulatedFields/Parallel/ZapSugared-10       	 4523709	        54.21 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/AccumulatedFields/Parallel/Zerolog-10          	10526719	        24.44 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/AccumulatedFields/Parallel/Phuslu-10           	13482009	        22.21 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/AccumulatedFields/Parallel/Slog-10             	 1000000	       212.0 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/AccumulatedFields/Parallel/Logrus-10           	  111813	      2233 ns/op	    2204 B/op	      53 allocs/op
BenchmarkComparisonEncodeOnly/CallsiteFields/Serial/Nexuer-10                	   52479	      4284 ns/op	      24 B/op	       1 allocs/op
BenchmarkComparisonEncodeOnly/CallsiteFields/Serial/Zap-10                   	  121062	      2006 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/CallsiteFields/Serial/ZapSugared-10            	   87483	      2743 ns/op	    1482 B/op	       4 allocs/op
BenchmarkComparisonEncodeOnly/CallsiteFields/Serial/Zerolog-10               	  123450	      1972 ns/op	     184 B/op	      11 allocs/op
BenchmarkComparisonEncodeOnly/CallsiteFields/Serial/Phuslu-10                	  152388	      1590 ns/op	      24 B/op	       1 allocs/op
BenchmarkComparisonEncodeOnly/CallsiteFields/Serial/Slog-10                  	   44538	      5136 ns/op	     304 B/op	       5 allocs/op
BenchmarkComparisonEncodeOnly/CallsiteFields/Serial/Logrus-10                	   29520	      8305 ns/op	    3017 B/op	      59 allocs/op
BenchmarkComparisonEncodeOnly/CallsiteFields/Parallel/Nexuer-10              	  289904	       844.9 ns/op	      24 B/op	       1 allocs/op
BenchmarkComparisonEncodeOnly/CallsiteFields/Parallel/Zap-10                 	  876205	       346.2 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonEncodeOnly/CallsiteFields/Parallel/ZapSugared-10          	  293667	      1026 ns/op	    1488 B/op	       4 allocs/op
BenchmarkComparisonEncodeOnly/CallsiteFields/Parallel/Zerolog-10             	  521450	       574.9 ns/op	     185 B/op	      11 allocs/op
BenchmarkComparisonEncodeOnly/CallsiteFields/Parallel/Phuslu-10              	 1000000	       301.6 ns/op	      24 B/op	       1 allocs/op
BenchmarkComparisonEncodeOnly/CallsiteFields/Parallel/Slog-10                	  190430	      1197 ns/op	     306 B/op	       5 allocs/op
BenchmarkComparisonEncodeOnly/CallsiteFields/Parallel/Logrus-10              	   91849	      2752 ns/op	    3046 B/op	      59 allocs/op
BenchmarkComparisonWritePath/Message/Serial/Nexuer-10                        	 1278285	       187.3 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/Message/Serial/Zap-10                           	  718213	       334.8 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/Message/Serial/ZapSugared-10                    	  668911	       357.2 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/Message/Serial/Zerolog-10                       	 1594255	       151.8 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/Message/Serial/Phuslu-10                        	 3172533	        75.39 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/Message/Serial/Slog-10                          	  532479	       463.0 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/Message/Serial/Logrus-10                        	  202465	      1160 ns/op	     777 B/op	      19 allocs/op
BenchmarkComparisonWritePath/Message/Parallel/Nexuer-10                      	 1227423	       195.0 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/Message/Parallel/Zap-10                         	 4738552	        50.61 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/Message/Parallel/ZapSugared-10                  	 4019956	        64.06 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/Message/Parallel/Zerolog-10                     	10734952	        23.52 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/Message/Parallel/Phuslu-10                      	14828505	        16.95 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/Message/Parallel/Slog-10                        	 1000000	       237.8 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/Message/Parallel/Logrus-10                      	  281800	       904.6 ns/op	     779 B/op	      19 allocs/op
BenchmarkComparisonWritePath/ShortFields/Serial/Nexuer-10                    	  741321	       316.7 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/ShortFields/Serial/Zap-10                       	  528531	       465.3 ns/op	     192 B/op	       1 allocs/op
BenchmarkComparisonWritePath/ShortFields/Serial/ZapSugared-10                	  390254	       618.5 ns/op	     384 B/op	       1 allocs/op
BenchmarkComparisonWritePath/ShortFields/Serial/Zerolog-10                   	 1244616	       194.0 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/ShortFields/Serial/Phuslu-10                    	 2284174	       105.0 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/ShortFields/Serial/Slog-10                      	  391263	       609.3 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/ShortFields/Serial/Logrus-10                    	  112678	      2136 ns/op	    1603 B/op	      30 allocs/op
BenchmarkComparisonWritePath/ShortFields/Parallel/Nexuer-10                  	 1000000	       206.2 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/ShortFields/Parallel/Zap-10                     	 1531222	       159.1 ns/op	     192 B/op	       1 allocs/op
BenchmarkComparisonWritePath/ShortFields/Parallel/ZapSugared-10              	 1000000	       242.5 ns/op	     385 B/op	       1 allocs/op
BenchmarkComparisonWritePath/ShortFields/Parallel/Zerolog-10                 	 7585544	        29.11 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/ShortFields/Parallel/Phuslu-10                  	12887086	        18.72 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/ShortFields/Parallel/Slog-10                    	  952821	       236.4 ns/op	       0 B/op	       0 allocs/op
BenchmarkComparisonWritePath/ShortFields/Parallel/Logrus-10                  	  193850	      1254 ns/op	    1609 B/op	      30 allocs/op
BenchmarkSlogHandlers/JSON/Message/Standard-10                               	  585955	       411.0 ns/op	       0 B/op	       0 allocs/op
BenchmarkSlogHandlers/JSON/Message/Nexuer-10                                 	  601591	       394.4 ns/op	       0 B/op	       0 allocs/op
BenchmarkSlogHandlers/JSON/Fields5/Standard-10                               	  368658	       662.4 ns/op	       0 B/op	       0 allocs/op
BenchmarkSlogHandlers/JSON/Fields5/Nexuer-10                                 	  382099	       624.4 ns/op	       0 B/op	       0 allocs/op
BenchmarkSlogHandlers/JSON/IntSlice/Standard-10                              	  340381	       717.9 ns/op	      24 B/op	       1 allocs/op
BenchmarkSlogHandlers/JSON/IntSlice/Nexuer-10                                	  452378	       523.9 ns/op	       0 B/op	       0 allocs/op
BenchmarkSlogHandlers/Text/Message/Standard-10                               	  372200	       645.9 ns/op	       0 B/op	       0 allocs/op
BenchmarkSlogHandlers/Text/Message/Nexuer-10                                 	  385639	       631.1 ns/op	       0 B/op	       0 allocs/op
BenchmarkSlogHandlers/Text/Fields5/Standard-10                               	  260050	       923.9 ns/op	       0 B/op	       0 allocs/op
BenchmarkSlogHandlers/Text/Fields5/Nexuer-10                                 	  273393	       880.6 ns/op	       0 B/op	       0 allocs/op
BenchmarkSlogHandlers/Text/IntSlice/Standard-10                              	  176054	      1357 ns/op	     104 B/op	      11 allocs/op
BenchmarkSlogHandlers/Text/IntSlice/Nexuer-10                                	  261040	       917.9 ns/op	       0 B/op	       0 allocs/op
PASS
ok  	github.com/nexuer/log/benchmarks	37.762s
```
