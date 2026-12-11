# HARSH MATRIX: results

**Tree:** main a0509cbee1cffaf30c54dd0f112d72b667e26819

**Minimums used for the verdict** (calls / failed): fast kinds 1000000 / 10000 without -race, 200000 / 2000 with -race; slow kinds (^(rows-stream|rows-small|hang|batch|tx|m-.*|copyto|copyfrom|resetsession|watch|pipe-twice|pubsub-slow)$) 200000 / 2000 and 50000 / 500. A cell below its minimum is INCONCLUSIVE.

Columns: calls and failed are from the run without -race; `race run` is calls/failed of the -race run of the same cell; WRONG, panics, hangs are the sums of both runs; SLOW = calls that returned more than 1 s after their deadline (both runs); races = DATA RACE reports attributed to the cell (R1 listed separately).

| cell (path / mode / kind) | calls | failed | WRONG | panics | hangs | SLOW | race run (calls/failed) | races | verdict | verdict at the proposed figures |
|---|---|---|---|---|---|---|---|---|---|---|
| memcached-binary / adaptive / get | 398211 | 23334 | 0 | 0 | 0 | 0 | 88816/12416 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-binary / adaptive / multiget | 299449 | 19078 | 0 | 0 | 0 | 0 | 66686/10248 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-binary / adaptive / set | 198650 | 18733 | 0 | 0 | 0 | 0 | 44498/8555 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-binary / bare / get | 444422 | 51012 | 0 | 0 | 0 | 0 | 89066/16706 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-binary / bare / multiget | 333054 | 40248 | 0 | 0 | 0 | 0 | 66420/13527 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-binary / bare / set | 222524 | 36252 | 0 | 0 | 0 | 0 | 44514/10863 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-binary / epoll / get | 443819 | 23779 | 0 | 0 | 0 | 0 | 89070/14236 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-binary / epoll / multiget | 334126 | 19679 | 0 | 0 | 0 | 0 | 66358/11848 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-binary / epoll / set | 222055 | 19295 | 0 | 0 | 0 | 0 | 44572/9901 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-binary / std / get | 445494 | 271 | 1 | 0 | 0 | 0 | 88877/610 | 26 | **FAIL** | FAIL |
| memcached-binary / std / multiget | 333129 | 223 | 0 | 0 | 0 | 0 | 66912/552 | 26 | **FAIL** | FAIL |
| memcached-binary / std / set | 221377 | 2214 | 0 | 0 | 0 | 0 | 44211/1171 | 26 | **FAIL** | FAIL |
| memcached-binary / unstarted / get | 444955 | 2672 | 5 | 0 | 0 | 0 | 88696/729 | 17 | **FAIL** | FAIL |
| memcached-binary / unstarted / multiget | 332089 | 2148 | 11 | 0 | 0 | 0 | 66907/696 | 17 | **FAIL** | FAIL |
| memcached-binary / unstarted / set | 222956 | 4698 | 0 | 0 | 0 | 0 | 44397/1309 | 17 | **FAIL** | FAIL |
| memcached-text / adaptive / get | 301622 | 16953 | 0 | 0 | 0 | 0 | 51154/10192 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-text / adaptive / gets | 150410 | 8652 | 0 | 0 | 0 | 0 | 25596/5103 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-text / adaptive / multiget | 225878 | 13865 | 0 | 0 | 0 | 0 | 38337/8003 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-text / adaptive / set | 150287 | 13546 | 0 | 0 | 0 | 0 | 25560/6561 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-text / adaptive / delete | 75281 | 23385 | 0 | 0 | 0 | 0 | 12736/6020 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-text / adaptive / incr | 75238 | 4092 | 0 | 0 | 0 | 0 | 12694/2571 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-text / bare / get | 296963 | 39110 | 0 | 0 | 0 | 0 | 61495/12178 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-text / bare / gets | 148936 | 19898 | 0 | 0 | 0 | 0 | 30897/6171 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-text / bare / multiget | 222747 | 30791 | 0 | 0 | 0 | 0 | 46348/9856 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-text / bare / set | 149122 | 25075 | 0 | 0 | 0 | 0 | 30559/7866 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-text / bare / delete | 74329 | 23701 | 0 | 0 | 0 | 0 | 15207/6475 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-text / bare / incr | 74158 | 9748 | 0 | 0 | 0 | 0 | 15494/3193 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-text / epoll / get | 133730 | 14172 | 0 | 0 | 0 | 0 | 59644/10958 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-text / epoll / gets | 66735 | 7057 | 0 | 0 | 0 | 0 | 29542/5454 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-text / epoll / multiget | 100250 | 11093 | 0 | 0 | 0 | 0 | 44686/8786 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-text / epoll / set | 66988 | 9391 | 0 | 0 | 0 | 0 | 29946/7124 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-text / epoll / delete | 33288 | 13111 | 0 | 0 | 0 | 0 | 14872/6767 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-text / epoll / incr | 33303 | 3417 | 0 | 0 | 0 | 0 | 14971/2750 | 0 | **INCONCLUSIVE** | CLEAN |
| memcached-text / std / get | 117559 | 3093 | 4 | 0 | 0 | 0 | 39567/1234 | 28 | **FAIL** | FAIL |
| memcached-text / std / gets | 58655 | 1505 | 1 | 0 | 0 | 0 | 19921/637 | 28 | **FAIL** | FAIL |
| memcached-text / std / multiget | 88370 | 2499 | 6 | 0 | 0 | 0 | 29810/1050 | 28 | **FAIL** | FAIL |
| memcached-text / std / set | 59071 | 2749 | 0 | 0 | 0 | 0 | 19962/964 | 28 | **FAIL** | FAIL |
| memcached-text / std / delete | 29370 | 5778 | 1 | 0 | 0 | 0 | 9931/1860 | 28 | **FAIL** | FAIL |
| memcached-text / std / incr | 29333 | 730 | 0 | 0 | 0 | 0 | 9975/332 | 28 | **FAIL** | FAIL |
| memcached-text / unstarted / get | 306864 | 4966 | 11 | 0 | 0 | 0 | 61580/2297 | 39 | **FAIL** | FAIL |
| memcached-text / unstarted / gets | 154221 | 2557 | 6 | 0 | 0 | 0 | 30772/1199 | 39 | **FAIL** | FAIL |
| memcached-text / unstarted / multiget | 231232 | 4336 | 12 | 0 | 0 | 0 | 46410/1938 | 39 | **FAIL** | FAIL |
| memcached-text / unstarted / set | 153988 | 4754 | 0 | 0 | 0 | 0 | 30736/1825 | 39 | **FAIL** | FAIL |
| memcached-text / unstarted / delete | 76804 | 17201 | 2 | 0 | 0 | 0 | 15307/4068 | 39 | **FAIL** | FAIL |
| memcached-text / unstarted / incr | 76891 | 1170 | 0 | 0 | 0 | 0 | 15195/551 | 39 | **FAIL** | FAIL |
| pg-native / bare / simple | 39061 | 631 | 0 | 0 | 0 | 0 | 13059/358 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / bare / ext-cached | 39110 | 604 | 0 | 0 | 0 | 0 | 13143/354 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / bare / ext-unnamed | 38607 | 211 | 0 | 0 | 0 | 0 | 13363/159 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / bare / rows-small | 19464 | 611 | 0 | 0 | 0 | 0 | 6662/248 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / bare / batch | 9734 | 1950 | 0 | 0 | 0 | 0 | 3404/1020 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / bare / tx | 19202 | 7257 | 0 | 0 | 0 | 0 | 6474/2963 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / bare / m-2then3 | 9615 | 234 | 12504 | 0 | 0 | 0 | 3283/160 | 0 | **FAIL** | FAIL |
| pg-native / bare / m-same | 9805 | 2248 | 0 | 0 | 0 | 0 | 3408/1208 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / bare / m-set-select | 9589 | 1738 | 0 | 0 | 0 | 0 | 3303/911 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / bare / m-select-update | 9624 | 3187 | 0 | 0 | 0 | 0 | 3394/1210 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / bare / m-update-select | 9569 | 3256 | 0 | 0 | 0 | 0 | 3410/1181 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / bare / m-insert-select | 9504 | 1977 | 0 | 0 | 0 | 0 | 3189/975 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / bare / m-select-insert | 9783 | 1989 | 0 | 0 | 0 | 0 | 3333/973 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / bare / m-exec-selects | 9742 | 1848 | 0 | 0 | 0 | 0 | 3214/923 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / bare / copyto | 9735 | 4227 | 0 | 0 | 0 | 0 | 3231/1497 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / bare / rows-stream | 2595 | 705 | 0 | 0 | 0 | 0 | 611/148 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / bare / hang | 5234 | 4772 | 0 | 0 | 40 | 146 | 1295/1120 | 0 | **FAIL** | FAIL |
| pg-native / bare / copyfrom | 65 | 18 | 0 | 0 | 16 | 0 | 78/26 | 0 | **FAIL** | FAIL |
| pg-native / epoll / simple | 5710 | 104 | 0 | 0 | 0 | 0 | 2623/102 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / epoll / ext-cached | 5806 | 85 | 0 | 0 | 0 | 0 | 2693/100 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / epoll / ext-unnamed | 5610 | 51 | 0 | 0 | 0 | 0 | 2596/61 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / epoll / rows-small | 2938 | 82 | 0 | 0 | 0 | 0 | 1318/67 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / epoll / batch | 1409 | 350 | 0 | 0 | 0 | 0 | 653/198 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / epoll / tx | 2823 | 1258 | 0 | 0 | 0 | 0 | 1318/620 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / epoll / m-2then3 | 1461 | 49 | 2010 | 0 | 0 | 0 | 644/46 | 0 | **FAIL** | FAIL |
| pg-native / epoll / m-same | 1392 | 336 | 0 | 0 | 0 | 0 | 637/214 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / epoll / m-set-select | 1423 | 307 | 0 | 0 | 0 | 0 | 664/201 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / epoll / m-select-update | 1435 | 380 | 0 | 0 | 0 | 0 | 637/207 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / epoll / m-update-select | 1439 | 353 | 0 | 0 | 0 | 0 | 627/213 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / epoll / m-insert-select | 1425 | 293 | 0 | 0 | 0 | 0 | 692/224 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / epoll / m-select-insert | 1405 | 319 | 0 | 0 | 0 | 0 | 674/232 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / epoll / m-exec-selects | 1413 | 308 | 0 | 0 | 0 | 0 | 655/202 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / epoll / copyto | 1424 | 610 | 0 | 0 | 0 | 0 | 673/317 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / epoll / rows-stream | 1049 | 78 | 0 | 0 | 0 | 0 | 222/30 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / epoll / hang | 2036 | 1625 | 0 | 0 | 19 | 80 | 463/405 | 0 | **FAIL** | FAIL |
| pg-native / epoll / copyfrom | 19 | 4 | 0 | 0 | 10 | 0 | 54/17 | 0 | **FAIL** | FAIL |
| pg-native / std / simple | 3711 | 965 | 0 | 0 | 0 | 0 | 3213/590 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / std / ext-cached | 3726 | 958 | 0 | 0 | 0 | 0 | 3201/606 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / std / ext-unnamed | 3687 | 1008 | 0 | 0 | 0 | 0 | 3254/564 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / std / rows-small | 1864 | 535 | 0 | 0 | 0 | 0 | 1576/285 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / std / batch | 959 | 212 | 0 | 0 | 0 | 0 | 856/142 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / std / tx | 1874 | 743 | 0 | 0 | 0 | 0 | 1574/482 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / std / m-2then3 | 948 | 238 | 1372 | 0 | 0 | 0 | 828/158 | 0 | **FAIL** | FAIL |
| pg-native / std / m-same | 956 | 222 | 0 | 0 | 0 | 0 | 850/161 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / std / m-set-select | 924 | 195 | 0 | 0 | 0 | 0 | 844/139 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / std / m-select-update | 926 | 212 | 0 | 0 | 0 | 0 | 784/150 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / std / m-update-select | 852 | 215 | 0 | 0 | 0 | 0 | 845/150 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / std / m-insert-select | 931 | 208 | 0 | 0 | 0 | 0 | 773/151 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / std / m-select-insert | 897 | 207 | 0 | 0 | 0 | 0 | 765/148 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / std / m-exec-selects | 939 | 207 | 0 | 0 | 0 | 0 | 827/118 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / std / copyto | 993 | 432 | 0 | 0 | 0 | 1 | 867/372 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / std / rows-stream | 110 | 106 | 0 | 0 | 4 | 1 | 65/61 | 0 | **FAIL** | FAIL |
| pg-native / std / hang | 213 | 212 | 0 | 0 | 6 | 0 | 115/110 | 0 | **FAIL** | FAIL |
| pg-native / std / copyfrom | 61 | 21 | 0 | 0 | 16 | 0 | 71/26 | 0 | **FAIL** | FAIL |
| pg-native / unstarted / simple | 8091 | 1721 | 0 | 0 | 0 | 2 | 8031/1858 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / unstarted / ext-cached | 7705 | 1675 | 0 | 0 | 0 | 2 | 7998/1724 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / unstarted / ext-unnamed | 7989 | 2022 | 0 | 0 | 0 | 1 | 7924/1971 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / unstarted / rows-small | 3869 | 1150 | 0 | 0 | 0 | 2 | 3932/1080 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / unstarted / batch | 1966 | 282 | 0 | 0 | 0 | 0 | 1938/286 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / unstarted / tx | 3902 | 1374 | 0 | 0 | 0 | 2 | 3937/1354 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / unstarted / m-2then3 | 1804 | 405 | 2854 | 0 | 0 | 0 | 1904/426 | 0 | **FAIL** | FAIL |
| pg-native / unstarted / m-same | 1975 | 425 | 0 | 0 | 0 | 0 | 1992/456 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / unstarted / m-set-select | 1918 | 243 | 0 | 0 | 0 | 0 | 1983/259 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / unstarted / m-select-update | 1916 | 366 | 0 | 0 | 0 | 0 | 2012/393 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / unstarted / m-update-select | 2050 | 365 | 0 | 0 | 0 | 0 | 1934/376 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / unstarted / m-insert-select | 2012 | 294 | 0 | 0 | 0 | 0 | 2018/308 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / unstarted / m-select-insert | 1954 | 308 | 0 | 0 | 0 | 0 | 2013/299 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / unstarted / m-exec-selects | 1955 | 267 | 0 | 0 | 0 | 0 | 1932/270 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / unstarted / copyto | 1944 | 781 | 0 | 0 | 0 | 1 | 1962/838 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-native / unstarted / rows-stream | 23 | 11 | 0 | 0 | 4 | 0 | 61/54 | 0 | **FAIL** | FAIL |
| pg-native / unstarted / hang | 44 | 34 | 0 | 0 | 10 | 0 | 120/115 | 0 | **FAIL** | FAIL |
| pg-native / unstarted / copyfrom | 81 | 30 | 0 | 0 | 16 | 0 | 91/41 | 0 | **FAIL** | FAIL |
| pg-sql / bare / simple | 19811 | 4749 | 0 | 0 | 0 | 0 | 9540/2723 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sql / bare / ext-cached | 20174 | 4990 | 0 | 0 | 0 | 0 | 9676/2923 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sql / bare / ext-unnamed | 20113 | 4995 | 0 | 0 | 0 | 0 | 9679/2666 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sql / bare / rows-small | 10027 | 3669 | 0 | 0 | 0 | 0 | 4927/1902 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sql / bare / batch | 5085 | 787 | 0 | 0 | 0 | 0 | 2494/466 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sql / bare / tx | 10099 | 4714 | 0 | 0 | 0 | 0 | 4880/2402 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sql / bare / m-2then3 | 4995 | 1176 | 5500 | 0 | 0 | 0 | 2469/825 | 0 | **FAIL** | FAIL |
| pg-sql / bare / m-same | 4907 | 1187 | 0 | 0 | 0 | 0 | 2409/755 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sql / bare / m-set-select | 5002 | 596 | 0 | 0 | 0 | 0 | 2378/520 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sql / bare / m-select-update | 5031 | 1248 | 0 | 0 | 0 | 0 | 2416/697 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sql / bare / m-update-select | 5038 | 1233 | 0 | 0 | 0 | 0 | 2560/732 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sql / bare / m-insert-select | 5001 | 837 | 0 | 0 | 0 | 0 | 2377/607 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sql / bare / m-select-insert | 5059 | 880 | 0 | 0 | 0 | 0 | 2500/607 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sql / bare / m-exec-selects | 5174 | 783 | 0 | 0 | 0 | 0 | 2381/428 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sql / bare / resetsession | 5090 | 2347 | 0 | 0 | 0 | 0 | 2495/1194 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sql / bare / rows-stream | 54 | 26 | 0 | 0 | 6 | 0 | 20/7 | 0 | **FAIL** | FAIL |
| pg-sql / bare / hang | 89 | 49 | 0 | 0 | 10 | 0 | 58/40 | 0 | **FAIL** | FAIL |
| pg-sqlreg / bare / simple | 20450 | 4883 | 0 | 0 | 0 | 0 | 9520/2684 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sqlreg / bare / ext-cached | 20105 | 5025 | 0 | 0 | 0 | 2 | 9668/2868 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sqlreg / bare / ext-unnamed | 20313 | 4837 | 0 | 0 | 0 | 0 | 9659/2742 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sqlreg / bare / rows-small | 10328 | 3745 | 0 | 0 | 0 | 1 | 4796/1999 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sqlreg / bare / batch | 5145 | 833 | 0 | 0 | 0 | 0 | 2397/416 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sqlreg / bare / tx | 10280 | 4752 | 0 | 0 | 0 | 0 | 4728/2342 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sqlreg / bare / m-2then3 | 4992 | 1193 | 5422 | 0 | 0 | 0 | 2372/795 | 0 | **FAIL** | FAIL |
| pg-sqlreg / bare / m-same | 5128 | 1319 | 0 | 0 | 0 | 0 | 2416/699 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sqlreg / bare / m-set-select | 5104 | 647 | 0 | 0 | 0 | 0 | 2403/477 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sqlreg / bare / m-select-update | 5141 | 1213 | 0 | 0 | 0 | 0 | 2357/682 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sqlreg / bare / m-update-select | 5104 | 1264 | 0 | 0 | 0 | 0 | 2373/637 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sqlreg / bare / m-insert-select | 5140 | 840 | 0 | 0 | 0 | 0 | 2369/635 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sqlreg / bare / m-select-insert | 5143 | 875 | 0 | 0 | 0 | 0 | 2416/596 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sqlreg / bare / m-exec-selects | 5139 | 779 | 0 | 0 | 0 | 0 | 2407/426 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sqlreg / bare / resetsession | 5043 | 2355 | 0 | 0 | 0 | 0 | 2440/1154 | 0 | **INCONCLUSIVE** | CLEAN |
| pg-sqlreg / bare / rows-stream | 14 | 4 | 0 | 0 | 1 | 0 | 58/23 | 0 | **FAIL** | FAIL |
| pg-sqlreg / bare / hang | 30 | 18 | 0 | 0 | 15 | 0 | 125/71 | 0 | **FAIL** | FAIL |
| redis/redis / adaptive / single | 15434 | 4272 | 0 | 0 | 0 | 0 | 6261/2244 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / adaptive / tx | 7704 | 2486 | 0 | 0 | 0 | 0 | 2979/1252 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / adaptive / watch | 7693 | 3351 | 0 | 0 | 0 | 0 | 3078/1501 | 10 | **FAIL** | FAIL |
| redis/redis / adaptive / pubsub | 14807 | 4055 | 0 | 0 | 0 | 0 | 2984/2091 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / adaptive / pubsub-slow | 7340 | 1115 | 0 | 0 | 0 | 0 | 1533/589 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / adaptive / pipe-retry | 16454 | 4033 | 0 | 0 | 0 | 5 | 3326/1223 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / adaptive / pipe-release | 16468 | 4057 | 0 | 0 | 0 | 0 | 3280/1197 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / bare / single | 121994 | 11752 | 0 | 0 | 0 | 0 | 53937/6268 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / bare / tx | 60891 | 6001 | 0 | 0 | 0 | 0 | 27120/3187 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / bare / watch | 61524 | 7755 | 0 | 0 | 0 | 0 | 26880/3884 | 14 | **FAIL** | FAIL |
| redis/redis / bare / pubsub | 473806 | 80026 | 0 | 0 | 0 | 0 | 103255/29805 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / bare / pubsub-slow | 236304 | 11613 | 0 | 0 | 0 | 0 | 51295/5494 | 0 | **CLEAN** | CLEAN |
| redis/redis / bare / pipe-retry | 185537 | 10937 | 0 | 0 | 0 | 0 | 34036/3923 | 13 | **FAIL** | FAIL |
| redis/redis / bare / pipe-release | 185642 | 10745 | 0 | 0 | 0 | 0 | 34069/4010 | 13 | **FAIL** | FAIL |
| redis/redis / bare / pipe-twice | 743 | 343 | 0 | 0 | 0 | 29 | 607/287 | 0 | **REFERENCE (not a gate)** | REFERENCE |
| redis/redis / epoll / single | 47550 | 11590 | 0 | 0 | 0 | 0 | 11354/3838 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / epoll / tx | 23965 | 6705 | 0 | 0 | 0 | 0 | 5625/2162 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / epoll / watch | 24055 | 9928 | 0 | 0 | 0 | 0 | 5817/2751 | 15 | **FAIL** | FAIL |
| redis/redis / epoll / pubsub | 16091 | 5097 | 0 | 0 | 0 | 0 | 2033/1401 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / epoll / pubsub-slow | 7920 | 1426 | 0 | 0 | 0 | 0 | 1022/352 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / epoll / pipe-retry | 59323 | 10368 | 0 | 0 | 0 | 1 | 6769/2005 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / epoll / pipe-release | 59214 | 10194 | 0 | 0 | 0 | 0 | 6703/1928 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / epoll / pipe-twice | 495 | 248 | 0 | 0 | 0 | 0 | 356/198 | 0 | **REFERENCE (not a gate)** | REFERENCE |
| redis/redis / std / single | 22354 | 3732 | 0 | 0 | 0 | 0 | 16158/2854 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / std / tx | 11200 | 1796 | 0 | 0 | 0 | 0 | 8141/1420 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / std / watch | 11094 | 2155 | 0 | 0 | 0 | 0 | 8079/1628 | 13 | **FAIL** | FAIL |
| redis/redis / std / pubsub | 70738 | 13894 | 0 | 0 | 0 | 0 | 13869/5027 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / std / pubsub-slow | 35708 | 3139 | 0 | 0 | 0 | 0 | 6946/1367 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / std / pipe-retry | 29955 | 3055 | 14 | 0 | 0 | 0 | 11306/1830 | 12 | **FAIL** | FAIL |
| redis/redis / std / pipe-release | 29751 | 3022 | 0 | 0 | 0 | 0 | 11328/1857 | 12 | **FAIL** | FAIL |
| redis/redis / std / pipe-twice | 716 | 340 | 0 | 0 | 0 | 20 | 601/298 | 0 | **REFERENCE (not a gate)** | REFERENCE |
| redis/redis / unstarted / single | 141236 | 12229 | 0 | 0 | 0 | 0 | 31985/5705 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / unstarted / tx | 70258 | 5961 | 0 | 0 | 0 | 0 | 16027/2831 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / unstarted / watch | 70305 | 7807 | 0 | 0 | 0 | 0 | 16242/3399 | 17 | **FAIL** | FAIL |
| redis/redis / unstarted / pubsub | 484111 | 68157 | 0 | 0 | 0 | 0 | 70925/19793 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / unstarted / pubsub-slow | 241671 | 9635 | 0 | 0 | 0 | 0 | 35647/4716 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/redis / unstarted / pipe-retry | 217147 | 10739 | 0 | 0 | 0 | 0 | 19515/3182 | 7 | **FAIL** | FAIL |
| redis/redis / unstarted / pipe-release | 216574 | 10829 | 0 | 0 | 0 | 0 | 19642/3255 | 7 | **FAIL** | FAIL |
| redis/redis / unstarted / pipe-twice | 789 | 389 | 0 | 0 | 0 | 15 | 628/311 | 0 | **REFERENCE (not a gate)** | REFERENCE |
| redis/valkey / bare / single | 70280 | 11283 | 0 | 0 | 0 | 0 | 17101/4286 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/valkey / bare / tx | 34802 | 5581 | 0 | 0 | 0 | 0 | 8443/2127 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/valkey / bare / watch | 34976 | 6852 | 0 | 0 | 0 | 0 | 8565/2496 | 18 | **FAIL** | FAIL |
| redis/valkey / bare / pipe-retry | 98811 | 8102 | 0 | 0 | 0 | 1 | 10752/2482 | 4 | **FAIL** | FAIL |
| redis/valkey / bare / pipe-release | 99119 | 8037 | 0 | 0 | 0 | 0 | 10448/2442 | 4 | **FAIL** | FAIL |
| redis/valkey / epoll / single | 13508 | 3778 | 0 | 0 | 0 | 0 | 11930/3946 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/valkey / epoll / tx | 6728 | 2162 | 0 | 0 | 0 | 0 | 5925/2325 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/valkey / epoll / watch | 6772 | 2978 | 0 | 0 | 0 | 0 | 6076/2874 | 13 | **FAIL** | FAIL |
| redis/valkey / epoll / pipe-retry | 16875 | 3485 | 0 | 0 | 0 | 5 | 5310/1770 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/valkey / epoll / pipe-release | 16709 | 3386 | 0 | 0 | 0 | 0 | 5341/1828 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/valkey / std / single | 12827 | 3225 | 0 | 0 | 0 | 0 | 6205/1533 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/valkey / std / tx | 6419 | 1604 | 0 | 0 | 0 | 0 | 3147/724 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/valkey / std / watch | 6388 | 1835 | 0 | 0 | 0 | 0 | 3183/867 | 12 | **FAIL** | FAIL |
| redis/valkey / std / pipe-retry | 17858 | 2517 | 0 | 0 | 0 | 5 | 3003/724 | 3 | **FAIL** | FAIL |
| redis/valkey / std / pipe-release | 17991 | 2537 | 0 | 0 | 0 | 1 | 2887/656 | 3 | **FAIL** | FAIL |
| redis/valkey / unstarted / single | 50837 | 10004 | 0 | 0 | 0 | 0 | 15402/4541 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/valkey / unstarted / tx | 25337 | 5101 | 0 | 0 | 0 | 0 | 7537/2145 | 0 | **INCONCLUSIVE** | CLEAN |
| redis/valkey / unstarted / watch | 25437 | 6186 | 0 | 0 | 0 | 0 | 7488/2529 | 17 | **FAIL** | FAIL |
| redis/valkey / unstarted / pipe-retry | 95042 | 7757 | 0 | 0 | 0 | 1 | 12083/2501 | 7 | **FAIL** | FAIL |
| redis/valkey / unstarted / pipe-release | 95076 | 7726 | 1 | 0 | 0 | 1 | 12057/2462 | 7 | **FAIL** | FAIL |
| rediscluster / bare / single | 59994 | 9910 | 0 | 0 | 0 | 0 | 15311/3983 | 0 | **INCONCLUSIVE** | CLEAN |
| rediscluster / bare / pipeline | 30128 | 39167 | 0 | 0 | 0 | 0 | 7670/12455 | 3 | **FAIL** | FAIL |
| rediscluster / bare / tx | 30097 | 4112 | 0 | 0 | 0 | 0 | 7543/1900 | 0 | **INCONCLUSIVE** | CLEAN |
| rediscluster / epoll / single | 19504 | 6476 | 0 | 0 | 0 | 0 | 12490/4830 | 0 | **INCONCLUSIVE** | CLEAN |
| rediscluster / epoll / pipeline | 9733 | 17474 | 0 | 0 | 0 | 0 | 6308/13267 | 0 | **INCONCLUSIVE** | CLEAN |
| rediscluster / epoll / tx | 9886 | 3113 | 0 | 0 | 0 | 0 | 6300/2569 | 0 | **INCONCLUSIVE** | CLEAN |
| rediscluster / unstarted / single | 52749 | 10126 | 0 | 0 | 0 | 0 | 14688/4057 | 0 | **INCONCLUSIVE** | CLEAN |
| rediscluster / unstarted / pipeline | 26492 | 35998 | 0 | 0 | 0 | 0 | 7390/12431 | 2 | **FAIL** | FAIL |
| rediscluster / unstarted / tx | 26246 | 4397 | 0 | 0 | 0 | 0 | 7491/2044 | 0 | **INCONCLUSIVE** | CLEAN |

Verdict count: INCONCLUSIVE 153, FAIL 61, CLEAN 1, REFERENCE 4

## FAIL cells: what failed (first 3 wrong values verbatim)

### memcached-binary / std / get
- (race) ` [get id=1-24220 tight=true d=222µs] Get(hm52382472-k59)="v-hm52382472-k203|xxxxxxxxxxxxxxxxxxxxxx" (len 24018)`
- DATA RACE x2 [untagged] read: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385) || prev write: driver/memcached.putRequest() (state.go:176) <- driver/memcached.(*Client).GetMulti.func1.deferwrap1() (commands.go:436)
- DATA RACE x2 [untagged] write: driver/memcached.getRequest() (state.go:144) <- driver/memcached.(*memcachedConn).execBinary() (conn.go:508) || prev read: driver/memcached.(*mcState).dispatchBinary() (state.go:384) <- driver/memcached.(*mcState).processBinary() (state.go:365)
- DATA RACE x2 [untagged] read: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execBinary() (conn.go:508) || prev write: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385)
### memcached-binary / std / multiget
- DATA RACE x2 [untagged] read: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385) || prev write: driver/memcached.putRequest() (state.go:176) <- driver/memcached.(*Client).GetMulti.func1.deferwrap1() (commands.go:436)
- DATA RACE x2 [untagged] write: driver/memcached.getRequest() (state.go:144) <- driver/memcached.(*memcachedConn).execBinary() (conn.go:508) || prev read: driver/memcached.(*mcState).dispatchBinary() (state.go:384) <- driver/memcached.(*mcState).processBinary() (state.go:365)
- DATA RACE x2 [untagged] read: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execBinary() (conn.go:508) || prev write: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385)
### memcached-binary / std / set
- DATA RACE x2 [untagged] read: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385) || prev write: driver/memcached.putRequest() (state.go:176) <- driver/memcached.(*Client).GetMulti.func1.deferwrap1() (commands.go:436)
- DATA RACE x2 [untagged] write: driver/memcached.getRequest() (state.go:144) <- driver/memcached.(*memcachedConn).execBinary() (conn.go:508) || prev read: driver/memcached.(*mcState).dispatchBinary() (state.go:384) <- driver/memcached.(*mcState).processBinary() (state.go:365)
- DATA RACE x2 [untagged] read: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execBinary() (conn.go:508) || prev write: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385)
### memcached-binary / unstarted / get
- (norace) ` [get id=7-22817 tight=true d=191µs] Get(hm667535927-k166)="v-hm667535927-k9|xxxxxxxxxxxxxxxxxxxxxxx" (len 24017)`
- (norace) ` [get id=6-23442 tight=false d=5s] Get(hm667535927-k394)="v-hm667535927-k431|xxxxxxxxxxxxxxxxxxxxx" (len 24019)`
- (norace) ` [get id=0-29528 tight=false d=5s] Get(hm667535927-k38)="v-hm667535927-k302|xxxxxxxxxxxxxxxxxxxxx" (len 24019)`
- DATA RACE x2 [untagged] read: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385) || prev write: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385)
- DATA RACE x2 [untagged] write: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385) || prev write: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385)
- DATA RACE x1 [untagged] read: driver/memcached.putRequest() (state.go:173) <- driver/memcached.(*Client).GetMulti.func1.deferwrap1() (commands.go:436) || prev write: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385)
### memcached-binary / unstarted / multiget
- (norace) ` [multiget id=4-8697 tight=false d=5s] GetMulti([hm667535927-k82 hm667535927-k326 hm667535927-k138]) returned foreign key hm667535927-k116="v-hm667535927-k116|xxxxxxxxxxxxxxxxxxxxx"`
- (norace) ` [multiget id=6-9624 tight=true d=213µs] GetMulti([hm667535927-k185 hm667535927-k300 hm667535927-k339]) returned foreign key ="v-hm667535927-k138|xxxxxxxxxxxxxxxxxxxxx"`
- (norace) ` [multiget id=6-16965 tight=true d=175µs] GetMulti([hm667535927-k266 hm667535927-k374 hm667535927-k164]) returned foreign key ="v-hm667535927-k415|xxxxxxxxxxxxxxxxxxxxx"`
- DATA RACE x2 [untagged] read: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385) || prev write: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385)
- DATA RACE x2 [untagged] write: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385) || prev write: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385)
- DATA RACE x1 [untagged] read: driver/memcached.putRequest() (state.go:173) <- driver/memcached.(*Client).GetMulti.func1.deferwrap1() (commands.go:436) || prev write: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385)
### memcached-binary / unstarted / set
- DATA RACE x2 [untagged] read: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385) || prev write: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385)
- DATA RACE x2 [untagged] write: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385) || prev write: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385)
- DATA RACE x1 [untagged] read: driver/memcached.putRequest() (state.go:173) <- driver/memcached.(*Client).GetMulti.func1.deferwrap1() (commands.go:436) || prev write: driver/memcached.(*mcState).dispatchBinaryMulti() (state.go:456) <- driver/memcached.(*mcState).dispatchBinary() (state.go:385)
### memcached-text / std / get
- (norace) ` [get id=6-39964 tight=false d=5s] Get(hm140242678-k442)="v-hm140242678-k183|xxxxxxxxxxxxxxxxxxxxx" (len 24019)`
- (norace) ` [get id=7-40766 tight=false d=5s] Get(hm140242678-k103)="v-hm140242678-k331|xxxxxxxxxxxxxxxxxxxxx" (len 24019)`
- (norace) ` [get id=7-44561 tight=false d=5s] Get(hm140242678-k37)="v-hm140242678-k466|xxxxxxxxxxxxxxxxxxxxx" (len 24019)`
- DATA RACE x5 [untagged] read: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execText() (conn.go:442) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x4 [untagged] write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x3 [untagged] read: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
### memcached-text / std / gets
- (norace) ` [gets id=4-21284 tight=true d=218µs] Gets(hm140242678-k237)=key "hm140242678-k128" "v-hm140242678-k128|xxxxxxxxxxxxxxxxxxxxx" (len 24019)`
- DATA RACE x5 [untagged] read: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execText() (conn.go:442) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x4 [untagged] write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x3 [untagged] read: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
### memcached-text / std / multiget
- (norace) ` [multiget id=0-12223 tight=false d=5s] GetMulti([hm140242678-k318 hm140242678-k470 hm140242678-k55]) returned foreign key hm140242678-k395="v-hm140242678-k395|xxxxxxxxxxxxxxxxxxxxx"`
- (norace) ` [multiget id=6-21961 tight=true d=271µs] GetMulti([hm140242678-k60 hm140242678-k346 hm140242678-k59]) returned foreign key hm140242678-k498="v-hm140242678-k498|xxxxxxxxxxxxxxxxxxxxx"`
- (norace) ` [multiget id=5-29985 tight=false d=5s] GetMulti([hm140242678-k290 hm140242678-k29 hm140242678-k151]) returned foreign key hm140242678-k190="v-hm140242678-k190|xxxxxxxxxxxxxxxxxxxxx"`
- DATA RACE x5 [untagged] read: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execText() (conn.go:442) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x4 [untagged] write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x3 [untagged] read: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
### memcached-text / std / set
- DATA RACE x5 [untagged] read: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execText() (conn.go:442) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x4 [untagged] write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x3 [untagged] read: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
### memcached-text / std / delete
- (norace) ` [delete id=6-25788 tight=false d=5s] Get(hm140242678-d6-25788) after Delete => "v-hm140242678-k202|xxxxxxxxxxxxxxxxxxxxx" (len 24019)`
- DATA RACE x5 [untagged] read: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execText() (conn.go:442) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x4 [untagged] write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x3 [untagged] read: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
### memcached-text / std / incr
- DATA RACE x5 [untagged] read: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execText() (conn.go:442) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x4 [untagged] write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x3 [untagged] read: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
### memcached-text / unstarted / get
- (norace) ` [get id=2-3346 tight=true d=223µs] Get(hm82504387-k7)="v-hm82504387-k256|xxxxxxxxxxxxxxxxxxxxxx" (len 24018)`
- (norace) ` [get id=5-30766 tight=false d=5s] Get(hm82504387-k439)="v-hm82504387-k208|xxxxxxxxxxxxxxxxxxxxxx" (len 24018)`
- (norace) ` [get id=0-42769 tight=true d=389µs] Get(hm82504387-k45)="v-hm82504387-k1|xxxxxxxxxxxxxxxxxxxxxxxx" (len 24016)`
- DATA RACE x6 [untagged] read: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x4 [untagged] read: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execText() (conn.go:442) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x3 [untagged] read: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execText() (conn.go:442)
### memcached-text / unstarted / gets
- (norace) ` [gets id=3-13326 tight=true d=29µs] Gets(hm82504387-k276)=key "hm82504387-k448" "v-hm82504387-k448|xxxxxxxxxxxxxxxxxxxxxx" (len 24018)`
- (norace) ` [gets id=2-18762 tight=false d=5s] Gets(hm82504387-k216)=key "hm82504387-k310" "v-hm82504387-k310|xxxxxxxxxxxxxxxxxxxxxx" (len 24018)`
- (norace) ` [gets id=3-97589 tight=false d=5s] Gets(hm82504387-k162)=key "hm82504387-k399" "v-hm82504387-k399|xxxxxxxxxxxxxxxxxxxxxx" (len 24018)`
- DATA RACE x6 [untagged] read: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x4 [untagged] read: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execText() (conn.go:442) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x3 [untagged] read: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execText() (conn.go:442)
### memcached-text / unstarted / multiget
- (norace) ` [multiget id=7-2686 tight=true d=26µs] GetMulti([hm82504387-k316 hm82504387-k226 hm82504387-k148]) returned foreign key hm82504387-k416="v-hm82504387-k416|xxxxxxxxxxxxxxxxxxxxxx"`
- (norace) ` [multiget id=0-7877 tight=false d=5s] GetMulti([hm82504387-k234 hm82504387-k410 hm82504387-k352]) returned foreign key hm82504387-k327="v-hm82504387-k327|xxxxxxxxxxxxxxxxxxxxxx"`
- (norace) ` [multiget id=6-17298 tight=false d=5s] GetMulti([hm82504387-k285 hm82504387-k55 hm82504387-k252]) returned foreign key hm82504387-k25="v-hm82504387-k25|xxxxxxxxxxxxxxxxxxxxxxx"`
- DATA RACE x6 [untagged] read: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x4 [untagged] read: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execText() (conn.go:442) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x3 [untagged] read: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execText() (conn.go:442)
### memcached-text / unstarted / set
- DATA RACE x6 [untagged] read: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x4 [untagged] read: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execText() (conn.go:442) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x3 [untagged] read: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execText() (conn.go:442)
### memcached-text / unstarted / delete
- (norace) ` [delete id=5-70710 tight=false d=5s] Get(hm82504387-d5-70710) after Delete => "v-hm82504387-k19|xxxxxxxxxxxxxxxxxxxxxxx" (len 24017)`
- (norace) ` [delete id=2-119119 tight=true d=144µs] Get(hm82504387-d2-119119) after Delete => "v-hm82504387-k444|xxxxxxxxxxxxxxxxxxxxxx" (len 24018)`
- DATA RACE x6 [untagged] read: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x4 [untagged] read: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execText() (conn.go:442) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x3 [untagged] read: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execText() (conn.go:442)
### memcached-text / unstarted / incr
- DATA RACE x6 [untagged] read: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x4 [untagged] read: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execText() (conn.go:442) || prev write: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248)
- DATA RACE x3 [untagged] read: driver/memcached.(*mcState).dispatchText() (state.go:280) <- driver/memcached.(*mcState).processText() (state.go:248) || prev write: driver/memcached.getRequest() (state.go:146) <- driver/memcached.(*memcachedConn).execText() (conn.go:442)
### pg-native / bare / m-2then3
- (norace) ` [m-2then3 id=3-3 tight=false d=5s] multi m-2then3: Columns()=3 [?column? ?column? ?column?] but Scan of row 1 failed: celeris-postgres: Scan expected 2 dest, got 3`
- (norace) ` [m-2then3 id=2-4 tight=true d=190µs] multi m-2then3: Columns()=3 [?column? ?column? ?column?] but Scan of row 1 failed: celeris-postgres: Scan expected 2 dest, got 3`
- (norace) ` [m-2then3 id=2-8 tight=false d=5s] multi m-2then3: Columns()=3 [?column? ?column? ?column?] but Scan of row 1 failed: celeris-postgres: Scan expected 2 dest, got 3`
### pg-native / bare / hang
- hang (race): 40 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=1 kind=hang: call still running 5.1s past its deadline`; goroutine dump `hang-stack-pg-native-bare-pb-race.txt`
### pg-native / bare / copyfrom
- hang (norace): 8 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=0 kind=copyfrom: call still running 5.1s past its deadline`; goroutine dump `hang-stack-pg-native-bare-pc-norace.txt`
- hang (race): 8 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=2 kind=copyfrom: call still running 5.0s past its deadline`; goroutine dump `hang-stack-pg-native-bare-pc-race.txt`
### pg-native / epoll / m-2then3
- (norace) ` [m-2then3 id=1-0 tight=false d=5s] multi m-2then3: Columns()=3 [?column? ?column? ?column?] but Scan of row 1 failed: celeris-postgres: Scan expected 2 dest, got 3`
- (norace) ` [m-2then3 id=1-9 tight=false d=5s] multi m-2then3: Columns()=3 [?column? ?column? ?column?] but Scan of row 1 failed: celeris-postgres: Scan expected 2 dest, got 3`
- (norace) ` [m-2then3 id=2-16 tight=false d=5s] multi m-2then3: Columns()=3 [?column? ?column? ?column?] but Scan of row 1 failed: celeris-postgres: Scan expected 2 dest, got 3`
### pg-native / epoll / hang
- hang (race): 19 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=1 kind=hang: call still running 5.1s past its deadline`; goroutine dump `hang-stack-pg-native-epoll-pb-race.txt`
### pg-native / epoll / copyfrom
- hang (norace): 5 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=1 kind=copyfrom: call still running 5.2s past its deadline`; goroutine dump `hang-stack-pg-native-epoll-pc-norace.txt`
- hang (race): 5 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=7 kind=copyfrom: call still running 5.2s past its deadline`; goroutine dump `hang-stack-pg-native-epoll-pc-race.txt`
### pg-native / std / m-2then3
- (norace) ` [m-2then3 id=7-1 tight=false d=5s] multi m-2then3: Columns()=3 [?column? ?column? ?column?] but Scan of row 1 failed: celeris-postgres: Scan expected 2 dest, got 3`
- (norace) ` [m-2then3 id=4-5 tight=true d=248µs] multi m-2then3: Columns()=3 [?column? ?column? ?column?] but Scan of row 1 failed: celeris-postgres: Scan expected 2 dest, got 3`
- (norace) ` [m-2then3 id=5-7 tight=false d=5s] multi m-2then3: Columns()=3 [?column? ?column? ?column?] but Scan of row 1 failed: celeris-postgres: Scan expected 2 dest, got 3`
### pg-native / std / rows-stream
- hang (norace): 3 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=3 kind=rows-stream: call still running 5.2s past its deadline`; goroutine dump `hang-stack-pg-native-std-pb-norace.txt`
- hang (race): 1 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=7 kind=rows-stream: call still running 5.1s past its deadline`; goroutine dump `hang-stack-pg-native-std-pb-race.txt`
### pg-native / std / hang
- hang (norace): 1 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=6 kind=hang: call still running 5.2s past its deadline`; goroutine dump `hang-stack-pg-native-std-pb-norace.txt`
- hang (race): 5 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=1 kind=hang: call still running 5.3s past its deadline`; goroutine dump `hang-stack-pg-native-std-pb-race.txt`
### pg-native / std / copyfrom
- hang (norace): 8 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=2 kind=copyfrom: call still running 5.0s past its deadline`; goroutine dump `hang-stack-pg-native-std-pc-norace.txt`
- hang (race): 8 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=7 kind=copyfrom: call still running 5.2s past its deadline`; goroutine dump `hang-stack-pg-native-std-pc-race.txt`
### pg-native / unstarted / m-2then3
- (norace) ` [m-2then3 id=3-6 tight=false d=5s] multi m-2then3: Columns()=3 [?column? ?column? ?column?] but Scan of row 1 failed: celeris-postgres: Scan expected 2 dest, got 3`
- (norace) ` [m-2then3 id=6-56 tight=true d=148µs] multi m-2then3: Columns()=3 [?column? ?column? ?column?] but Scan of row 1 failed: celeris-postgres: Scan expected 2 dest, got 3`
- (norace) ` [m-2then3 id=6-73 tight=true d=308µs] multi m-2then3: Columns()=3 [?column? ?column? ?column?] but Scan of row 1 failed: celeris-postgres: Scan expected 2 dest, got 3`
### pg-native / unstarted / rows-stream
- hang (norace): 2 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=6 kind=rows-stream: call still running 5.2s past its deadline`; goroutine dump `hang-stack-pg-native-unstarted-pb-norace.txt`
- hang (race): 2 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=5 kind=rows-stream: call still running 5.2s past its deadline`; goroutine dump `hang-stack-pg-native-unstarted-pb-race.txt`
### pg-native / unstarted / hang
- hang (norace): 6 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=0 kind=hang: call still running 5.2s past its deadline`; goroutine dump `hang-stack-pg-native-unstarted-pb-norace.txt`
- hang (race): 4 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=1 kind=hang: call still running 5.2s past its deadline`; goroutine dump `hang-stack-pg-native-unstarted-pb-race.txt`
### pg-native / unstarted / copyfrom
- hang (norace): 8 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=1 kind=copyfrom: call still running 5.2s past its deadline`; goroutine dump `hang-stack-pg-native-unstarted-pc-norace.txt`
- hang (race): 8 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=6 kind=copyfrom: call still running 5.0s past its deadline`; goroutine dump `hang-stack-pg-native-unstarted-pc-race.txt`
### pg-sql / bare / m-2then3
- (norace) ` [m-2then3 id=5-21 tight=false d=5s] multi m-2then3: Columns()=3 [?column? ?column? ?column?] but Scan of row 1 failed: sql: Scan error on column index 2, name "?column?": converting NULL to string is unsupported`
- (norace) ` [m-2then3 id=2-5 tight=false d=5s] multi m-2then3: Columns()=3 [?column? ?column? ?column?] but Scan of row 1 failed: sql: Scan error on column index 2, name "?column?": converting NULL to string is unsupported`
- (norace) ` [m-2then3 id=1-13 tight=true d=46µs] multi m-2then3: Columns()=3 [?column? ?column? ?column?] but Scan of row 1 failed: sql: Scan error on column index 2, name "?column?": converting NULL to string is unsupported`
### pg-sql / bare / rows-stream
- hang (norace): 3 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=4 kind=rows-stream: call still running 5.2s past its deadline`; goroutine dump `hang-stack-pg-sql-bare-pb-norace.txt`
- hang (race): 3 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=7 kind=rows-stream: call still running 5.1s past its deadline`; goroutine dump `hang-stack-pg-sql-bare-pb-race.txt`
### pg-sql / bare / hang
- hang (norace): 5 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=0 kind=hang: call still running 5.2s past its deadline`; goroutine dump `hang-stack-pg-sql-bare-pb-norace.txt`
- hang (race): 5 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=3 kind=hang: call still running 5.1s past its deadline`; goroutine dump `hang-stack-pg-sql-bare-pb-race.txt`
### pg-sqlreg / bare / m-2then3
- (norace) ` [m-2then3 id=7-5 tight=true d=256µs] multi m-2then3: Columns()=3 [?column? ?column? ?column?] but Scan of row 1 failed: sql: Scan error on column index 2, name "?column?": converting NULL to string is unsupported`
- (norace) ` [m-2then3 id=6-21 tight=true d=42µs] multi m-2then3: Columns()=3 [?column? ?column? ?column?] but Scan of row 1 failed: sql: Scan error on column index 2, name "?column?": converting NULL to string is unsupported`
- (norace) ` [m-2then3 id=5-19 tight=false d=5s] multi m-2then3: Columns()=3 [?column? ?column? ?column?] but Scan of row 1 failed: sql: Scan error on column index 2, name "?column?": converting NULL to string is unsupported`
### pg-sqlreg / bare / rows-stream
- hang (norace): 1 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=2 kind=rows-stream: call still running 5.1s past its deadline`; goroutine dump `hang-stack-pg-sqlreg-bare-pb-norace.txt`
### pg-sqlreg / bare / hang
- hang (norace): 7 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=1 kind=hang: call still running 5.0s past its deadline`; goroutine dump `hang-stack-pg-sqlreg-bare-pb-norace.txt`
- hang (race): 8 call(s) did not return within 5 s after their deadline, e.g. `HM HANG slot=2 kind=hang: call still running 5.2s past its deadline`; goroutine dump `hang-stack-pg-sqlreg-bare-pb-race.txt`
### redis/redis / adaptive / watch
- DATA RACE x7 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).exec() (conn.go:522) || prev read: driver/redis.(*Client).Watch() (commands.go:1036) <- internal/conn.handleH1Request() (h1.go:1484)
- DATA RACE x2 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).execManyInto() (conn.go:697) || prev read: driver/redis.(*Client).Watch() (commands.go:1036) <- internal/conn.handleH1Request() (h1.go:1484)
- DATA RACE x1 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).exec3() (conn.go:587) || prev read: driver/redis.(*Client).Watch() (commands.go:1036) <- internal/conn.handleH1Request() (h1.go:1484)
### redis/redis / bare / watch
- DATA RACE x8 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).exec() (conn.go:522) || prev read: driver/redis.(*Client).Watch() (commands.go:1036)
- DATA RACE x2 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).execManyInto() (conn.go:697) || prev read: driver/redis.(*Client).Watch() (commands.go:1036)
- DATA RACE x2 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).exec2() (conn.go:557) || prev read: driver/redis.(*Client).Watch() (commands.go:1036)
### redis/redis / bare / pipe-retry
- DATA RACE x5 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:289) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
- DATA RACE x4 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:282) || prev read: driver/redis.(*redisState).dispatch() (state.go:357) <- driver/redis.(*redisState).processRedis() (state.go:280)
- DATA RACE x2 [untagged] write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372) || prev write: driver/redis.(*Pipeline).reset() (pipeline.go:229) <- driver/redis.(*Pipeline).Release() (pipeline.go:172)
### redis/redis / bare / pipe-release
- DATA RACE x5 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:289) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
- DATA RACE x4 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:282) || prev read: driver/redis.(*redisState).dispatch() (state.go:357) <- driver/redis.(*redisState).processRedis() (state.go:280)
- DATA RACE x2 [untagged] write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372) || prev write: driver/redis.(*Pipeline).reset() (pipeline.go:229) <- driver/redis.(*Pipeline).Release() (pipeline.go:172)
### redis/redis / epoll / watch
- DATA RACE x11 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).exec() (conn.go:522) || prev read: driver/redis.(*Client).Watch() (commands.go:1036) <- internal/conn.handleH1Request() (h1.go:1484)
- DATA RACE x2 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).execManyInto() (conn.go:697) || prev read: driver/redis.(*Client).Watch() (commands.go:1036) <- internal/conn.handleH1Request() (h1.go:1484)
- DATA RACE x1 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).exec3() (conn.go:587) || prev read: driver/redis.(*Client).Watch() (commands.go:1036) <- internal/conn.handleH1Request() (h1.go:1484)
### redis/redis / std / watch
- DATA RACE x7 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).exec() (conn.go:522) || prev read: driver/redis.(*Client).Watch() (commands.go:1036) <- internal/engine/std.(*Bridge).ServeHTTP() (bridge.go:178)
- DATA RACE x2 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).execManyInto() (conn.go:697) || prev read: driver/redis.(*Client).Watch() (commands.go:1036) <- internal/engine/std.(*Bridge).ServeHTTP() (bridge.go:178)
- DATA RACE x2 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).exec2() (conn.go:557) || prev read: driver/redis.(*Client).Watch() (commands.go:1036) <- internal/engine/std.(*Bridge).ServeHTTP() (bridge.go:178)
### redis/redis / std / pipe-retry
- (norace) ` [pipe-retry id=6-2432 tight=false d=5s] PIPE-RETRY GET#0 hm317942379-k8 => "" (len 0)`
- (norace) ` [pipe-retry id=6-2432 tight=false d=5s] PIPE-RETRY GET#1 hm317942379-k123 => "" (len 0)`
- (norace) ` [pipe-retry id=6-2432 tight=false d=5s] PIPE-RETRY GET#2 hm317942379-k414 => "" (len 0)`
- DATA RACE x3 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:282) <- internal/engine/std.(*Bridge).ServeHTTP() (bridge.go:178) || prev read: driver/redis.(*redisState).dispatch() (state.go:357) <- driver/redis.(*redisState).processRedis() (state.go:280)
- DATA RACE x2 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:289) <- internal/engine/std.(*Bridge).ServeHTTP() (bridge.go:178) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
- DATA RACE x1 [untagged] write: driver/redis.(*Pipeline).reset() (pipeline.go:229) <- driver/redis.(*Pipeline).Release() (pipeline.go:172) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
### redis/redis / std / pipe-release
- DATA RACE x3 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:282) <- internal/engine/std.(*Bridge).ServeHTTP() (bridge.go:178) || prev read: driver/redis.(*redisState).dispatch() (state.go:357) <- driver/redis.(*redisState).processRedis() (state.go:280)
- DATA RACE x2 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:289) <- internal/engine/std.(*Bridge).ServeHTTP() (bridge.go:178) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
- DATA RACE x1 [untagged] write: driver/redis.(*Pipeline).reset() (pipeline.go:229) <- driver/redis.(*Pipeline).Release() (pipeline.go:172) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
### redis/redis / unstarted / watch
- DATA RACE x11 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).exec() (conn.go:522) || prev read: driver/redis.(*Client).Watch() (commands.go:1036)
- DATA RACE x2 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).exec2() (conn.go:557) || prev read: driver/redis.(*Client).Watch() (commands.go:1036)
- DATA RACE x2 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).execManyInto() (conn.go:697) || prev read: driver/redis.(*Client).Watch() (commands.go:1036)
### redis/redis / unstarted / pipe-retry
- DATA RACE x3 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:282) || prev read: driver/redis.(*redisState).dispatch() (state.go:357) <- driver/redis.(*redisState).processRedis() (state.go:280)
- DATA RACE x1 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:289) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
- DATA RACE x1 [untagged] write: driver/redis.(*Pipeline).reset() (pipeline.go:229) <- driver/redis.(*Pipeline).Release() (pipeline.go:172) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
### redis/redis / unstarted / pipe-release
- DATA RACE x3 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:282) || prev read: driver/redis.(*redisState).dispatch() (state.go:357) <- driver/redis.(*redisState).processRedis() (state.go:280)
- DATA RACE x1 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:289) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
- DATA RACE x1 [untagged] write: driver/redis.(*Pipeline).reset() (pipeline.go:229) <- driver/redis.(*Pipeline).Release() (pipeline.go:172) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
### redis/valkey / bare / watch
- DATA RACE x12 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).exec() (conn.go:522) || prev read: driver/redis.(*Client).Watch() (commands.go:1036)
- DATA RACE x2 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).execManyInto() (conn.go:697) || prev read: driver/redis.(*Client).Watch() (commands.go:1036)
- DATA RACE x2 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).exec2() (conn.go:557) || prev read: driver/redis.(*Client).Watch() (commands.go:1036)
### redis/valkey / bare / pipe-retry
- DATA RACE x2 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:282) || prev read: driver/redis.(*redisState).dispatch() (state.go:357) <- driver/redis.(*redisState).processRedis() (state.go:280)
- DATA RACE x1 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:289) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
- DATA RACE x1 [untagged] write: driver/redis.(*Pipeline).reset() (pipeline.go:229) <- driver/redis.(*Pipeline).Release() (pipeline.go:172) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
### redis/valkey / bare / pipe-release
- DATA RACE x2 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:282) || prev read: driver/redis.(*redisState).dispatch() (state.go:357) <- driver/redis.(*redisState).processRedis() (state.go:280)
- DATA RACE x1 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:289) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
- DATA RACE x1 [untagged] write: driver/redis.(*Pipeline).reset() (pipeline.go:229) <- driver/redis.(*Pipeline).Release() (pipeline.go:172) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
### redis/valkey / epoll / watch
- DATA RACE x8 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).exec() (conn.go:522) || prev read: driver/redis.(*Client).Watch() (commands.go:1036) <- internal/conn.handleH1Request() (h1.go:1484)
- DATA RACE x2 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).execManyInto() (conn.go:697) || prev read: driver/redis.(*Client).Watch() (commands.go:1036) <- internal/conn.handleH1Request() (h1.go:1484)
- DATA RACE x2 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).exec2() (conn.go:557) || prev read: driver/redis.(*Client).Watch() (commands.go:1036) <- internal/conn.handleH1Request() (h1.go:1484)
### redis/valkey / std / watch
- DATA RACE x6 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).exec() (conn.go:522) || prev read: driver/redis.(*Client).Watch() (commands.go:1036) <- internal/engine/std.(*Bridge).ServeHTTP() (bridge.go:178)
- DATA RACE x2 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).execManyInto() (conn.go:697) || prev read: driver/redis.(*Client).Watch() (commands.go:1036) <- internal/engine/std.(*Bridge).ServeHTTP() (bridge.go:178)
- DATA RACE x2 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).exec3() (conn.go:587) || prev read: driver/redis.(*Client).Watch() (commands.go:1036) <- internal/engine/std.(*Bridge).ServeHTTP() (bridge.go:178)
### redis/valkey / std / pipe-retry
- DATA RACE x1 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:289) <- internal/engine/std.(*Bridge).ServeHTTP() (bridge.go:178) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
- DATA RACE x1 [untagged] write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372) || prev write: driver/redis.(*Pipeline).reset() (pipeline.go:229) <- driver/redis.(*Pipeline).Release() (pipeline.go:172)
- DATA RACE x1 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:282) <- internal/engine/std.(*Bridge).ServeHTTP() (bridge.go:178) || prev read: driver/redis.(*redisState).dispatch() (state.go:357) <- driver/redis.(*redisState).processRedis() (state.go:280)
### redis/valkey / std / pipe-release
- DATA RACE x1 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:289) <- internal/engine/std.(*Bridge).ServeHTTP() (bridge.go:178) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
- DATA RACE x1 [untagged] write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372) || prev write: driver/redis.(*Pipeline).reset() (pipeline.go:229) <- driver/redis.(*Pipeline).Release() (pipeline.go:172)
- DATA RACE x1 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:282) <- internal/engine/std.(*Bridge).ServeHTTP() (bridge.go:178) || prev read: driver/redis.(*redisState).dispatch() (state.go:357) <- driver/redis.(*redisState).processRedis() (state.go:280)
### redis/valkey / unstarted / watch
- DATA RACE x11 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).exec() (conn.go:522) || prev read: driver/redis.(*Client).Watch() (commands.go:1036)
- DATA RACE x2 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).execManyInto() (conn.go:697) || prev read: driver/redis.(*Client).Watch() (commands.go:1036)
- DATA RACE x2 [FAIL on main: fixed by #1417 (queued): Client.Watch use-after-release] write: driver/redis.getRequest() (state.go:41) <- driver/redis.(*redisConn).exec2() (conn.go:557) || prev read: driver/redis.(*Client).Watch() (commands.go:1036)
### redis/valkey / unstarted / pipe-retry
- DATA RACE x2 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:282) || prev read: driver/redis.(*redisState).dispatch() (state.go:357) <- driver/redis.(*redisState).processRedis() (state.go:280)
- DATA RACE x2 [untagged] write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372) || prev write: driver/redis.(*Pipeline).reset() (pipeline.go:229) <- driver/redis.(*Pipeline).Release() (pipeline.go:172)
- DATA RACE x1 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:289) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
### redis/valkey / unstarted / pipe-release
- (race) ` [pipe-release id=1-958 tight=true d=317µs] PIPE-RELEASE GET#0 hm418530511-k355 => "v-hm418530511-k339|xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx" (len 24019)`
- DATA RACE x2 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:282) || prev read: driver/redis.(*redisState).dispatch() (state.go:357) <- driver/redis.(*redisState).processRedis() (state.go:280)
- DATA RACE x2 [untagged] write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372) || prev write: driver/redis.(*Pipeline).reset() (pipeline.go:229) <- driver/redis.(*Pipeline).Release() (pipeline.go:172)
- DATA RACE x1 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:289) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
### rediscluster / bare / pipeline
- DATA RACE x1 [untagged] write: driver/redis.(*Pipeline).reset() (pipeline.go:229) <- driver/redis.(*Pipeline).Release() (pipeline.go:172) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
- DATA RACE x1 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:282) <- driver/redis.(*ClusterPipeline).execRound.func1() (cluster.go:1542) || prev read: driver/redis.(*redisState).dispatch() (state.go:357) <- driver/redis.(*redisState).processRedis() (state.go:280)
- DATA RACE x1 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372) || prev write: driver/redis.(*Pipeline).Exec() (pipeline.go:289) <- driver/redis.(*ClusterPipeline).execRound.func1() (cluster.go:1542)
### rediscluster / unstarted / pipeline
- DATA RACE x1 [untagged] write: driver/redis.(*Pipeline).reset() (pipeline.go:229) <- driver/redis.(*Pipeline).Release() (pipeline.go:172) || prev write: driver/redis.(*redisState).extractDirect() (state.go:437) <- driver/redis.(*redisState).dispatch() (state.go:372)
- DATA RACE x1 [R3 (retry slab init in Exec vs dispatch/extractDirect)] write: driver/redis.(*Pipeline).Exec() (pipeline.go:282) <- driver/redis.(*ClusterPipeline).execRound.func1() (cluster.go:1542) || prev read: driver/redis.(*redisState).dispatch() (state.go:357) <- driver/redis.(*redisState).processRedis() (state.go:280)

## SLOW calls (> 1 s after the deadline), first lines

- `pg-native-bare-pb-norace` kind hang: 14 sampled; e.g. ` SLOW [hang id=1-5 tight=true d=818µs] returned 1.166s after its deadline (failed=false)`
- `pg-native-epoll-pb-norace` kind hang: 14 sampled; e.g. ` SLOW [hang id=6-6 tight=true d=843µs] returned 1.048s after its deadline (failed=false)`
- `pg-native-std-pa-race` kind copyto: 1 sampled; e.g. ` SLOW [copyto id=2-1876 tight=true d=134µs] returned 1.019s after its deadline (failed=true)`
- `pg-native-std-pb-norace` kind rows-stream: 1 sampled; e.g. ` SLOW [rows-stream id=1-0 tight=false d=5s] returned 30.187s after its deadline (failed=true)`
- `pg-native-unstarted-pa-norace` kind simple: 2 sampled; e.g. ` SLOW [simple id=0-21 tight=true d=195µs] returned 1.001s after its deadline (failed=true)`
- `pg-native-unstarted-pa-norace` kind ext-cached: 2 sampled; e.g. ` SLOW [ext-cached id=7-3194 tight=true d=40µs] returned 1.024s after its deadline (failed=true)`
- `pg-native-unstarted-pa-norace` kind ext-unnamed: 1 sampled; e.g. ` SLOW [ext-unnamed id=7-4193 tight=true d=73µs] returned 1.002s after its deadline (failed=true)`
- `pg-native-unstarted-pa-norace` kind rows-small: 2 sampled; e.g. ` SLOW [rows-small id=5-365 tight=true d=207µs] returned 1.063s after its deadline (failed=true)`
- `pg-native-unstarted-pa-norace` kind tx: 2 sampled; e.g. ` SLOW [tx id=0-922 tight=true d=383µs] returned 1s after its deadline (failed=true)`
- `pg-native-unstarted-pa-norace` kind copyto: 1 sampled; e.g. ` SLOW [copyto id=2-750 tight=true d=55µs] returned 1.059s after its deadline (failed=true)`
- `pg-sqlreg-bare-pa-norace` kind ext-cached: 2 sampled; e.g. ` SLOW [ext-cached id=7-640 tight=true d=74µs] returned 1.416s after its deadline (failed=true)`
- `pg-sqlreg-bare-pa-race` kind rows-small: 1 sampled; e.g. ` SLOW [rows-small id=7-7508 tight=true d=174µs] returned 1.001s after its deadline (failed=true)`
- `redis-redis-adaptive-g3-norace` kind pipe-retry: 1 sampled; e.g. ` SLOW [pipe-retry id=4-2792 tight=true d=277µs] returned 1.051s after its deadline (failed=true)`
- `redis-redis-bare-g4-norace` kind pipe-twice: 14 sampled; e.g. ` SLOW [pipe-twice id=5-1 tight=true d=170µs] returned 2.006s after its deadline (failed=false)`
- `redis-redis-epoll-g3-race` kind pipe-retry: 1 sampled; e.g. ` SLOW [pipe-retry id=7-400 tight=true d=97µs] returned 1.24s after its deadline (failed=true)`
- `redis-redis-std-g4-norace` kind pipe-twice: 14 sampled; e.g. ` SLOW [pipe-twice id=4-13 tight=true d=410µs] returned 2.004s after its deadline (failed=false)`
- `redis-redis-unstarted-g4-norace` kind pipe-twice: 14 sampled; e.g. ` SLOW [pipe-twice id=4-14 tight=true d=25µs] returned 2.003s after its deadline (failed=false)`
- `redis-valkey-bare-g3-race` kind pipe-retry: 1 sampled; e.g. ` SLOW [pipe-retry id=0-2586 tight=true d=280µs] returned 1.004s after its deadline (failed=true)`
- `redis-valkey-epoll-g3-norace` kind pipe-retry: 1 sampled; e.g. ` SLOW [pipe-retry id=4-1605 tight=true d=136µs] returned 1.022s after its deadline (failed=false)`
- `redis-valkey-std-g3-race` kind pipe-retry: 5 sampled; e.g. ` SLOW [pipe-retry id=1-141 tight=true d=87µs] returned 1.56s after its deadline (failed=true)`
- `redis-valkey-std-g3-race` kind pipe-release: 1 sampled; e.g. ` SLOW [pipe-release id=3-150 tight=true d=380µs] returned 1.077s after its deadline (failed=false)`
- `redis-valkey-unstarted-g3-race` kind pipe-retry: 1 sampled; e.g. ` SLOW [pipe-retry id=7-2921 tight=true d=343µs] returned 1.145s after its deadline (failed=true)`
- `redis-valkey-unstarted-g3-race` kind pipe-release: 1 sampled; e.g. ` SLOW [pipe-release id=5-2976 tight=true d=163µs] returned 1.095s after its deadline (failed=false)`

## Latency of cancelled calls: overshoot past the deadline in ms (p50 / p90 / p99 / max), no-race run

| cell | failed | p50 | p90 | p99 | max |
|---|---|---|---|---|---|
| pg-native / bare / tx | 7257 | 15.03 | 53.38 | 157.16 | 690.25 |
| pg-native / bare / copyto | 4227 | 10.33 | 33.66 | 105.55 | 547.80 |
| pg-native / bare / rows-stream | 705 | 0.41 | 8.14 | 41.22 | 108.53 |
| pg-native / bare / hang | 4772 | 19.91 | 86.32 | 237.56 | 438.02 |
| pg-native / bare / copyfrom | 18 | 1.65 | 7.71 | 9.96 | 31.17 |
| pg-native / epoll / tx | 1258 | 55.31 | 259.49 | 592.24 | 926.49 |
| pg-native / epoll / copyto | 610 | 32.07 | 164.91 | 395.11 | 515.74 |
| pg-native / epoll / rows-stream | 78 | 6.96 | 96.34 | 189.99 | 209.74 |
| pg-native / epoll / hang | 1625 | 23.47 | 110.98 | 354.14 | 709.45 |
| pg-native / epoll / copyfrom | 4 | 7.03 | 9.72 | 9.72 | 25.16 |
| pg-native / std / tx | 743 | 104.92 | 365.22 | 612.25 | 975.80 |
| pg-native / std / copyto | 432 | 73.38 | 243.72 | 547.65 | 637.70 |
| pg-native / std / rows-stream | 106 | 2.62 | 44.65 | 80.76 | 30187.42 |
| pg-native / std / hang | 212 | 3.47 | 21.83 | 133.44 | 184.46 |
| pg-native / std / copyfrom | 21 | 1.10 | 26.60 | 32.50 | 32.90 |
| pg-native / unstarted / tx | 1374 | 67.09 | 289.64 | 564.27 | 1018.61 |
| pg-native / unstarted / copyto | 781 | 65.58 | 251.73 | 507.43 | 1058.86 |
| pg-native / unstarted / rows-stream | 11 | 3.55 | 71.37 | 71.37 | 72.25 |
| pg-native / unstarted / hang | 34 | 4.03 | 42.88 | 66.18 | 73.76 |
| pg-native / unstarted / copyfrom | 30 | 0.62 | 64.77 | 205.25 | 342.10 |
| pg-sql / bare / tx | 4714 | 2.21 | 52.12 | 212.33 | 909.99 |
| pg-sql / bare / rows-stream | 26 | 0.53 | 1.16 | 2.15 | 3.94 |
| pg-sql / bare / hang | 49 | 4.27 | 55.29 | 115.06 | 200.13 |
| pg-sqlreg / bare / tx | 4752 | 2.14 | 49.10 | 207.42 | 927.82 |
| pg-sqlreg / bare / rows-stream | 4 | 0.14 | 0.14 | 0.14 | 0.38 |
| pg-sqlreg / bare / hang | 18 | 0.80 | 20.87 | 211.16 | 224.49 |
| redis/redis / adaptive / tx | 2486 | 0.26 | 4.55 | 72.07 | 328.14 |
| redis/redis / adaptive / watch | 3351 | 0.34 | 7.29 | 96.78 | 591.25 |
| redis/redis / adaptive / pubsub | 4055 | 0.23 | 3.60 | 38.25 | 449.85 |
| redis/redis / adaptive / pubsub-slow | 1115 | 0.17 | 2.69 | 20.41 | 219.89 |
| redis/redis / adaptive / pipe-retry | 4033 | 12.39 | 89.94 | 311.28 | 1051.19 |
| redis/redis / adaptive / pipe-release | 4057 | 0.29 | 2.92 | 27.49 | 192.22 |
| redis/redis / bare / tx | 6001 | 0.88 | 2.70 | 11.37 | 119.08 |
| redis/redis / bare / watch | 7755 | 1.05 | 4.65 | 17.87 | 233.42 |
| redis/redis / bare / pubsub | 80026 | 0.51 | 2.44 | 12.79 | 147.43 |
| redis/redis / bare / pubsub-slow | 11613 | 0.88 | 2.08 | 8.86 | 265.76 |
| redis/redis / bare / pipe-retry | 10937 | 8.41 | 26.26 | 74.85 | 227.89 |
| redis/redis / bare / pipe-release | 10745 | 0.93 | 2.15 | 7.32 | 67.87 |
| redis/redis / bare / pipe-twice | 343 | 0.07 | 1.06 | 5.29 | 38.19 |
| redis/redis / epoll / tx | 6705 | 0.18 | 2.17 | 13.33 | 247.36 |
| redis/redis / epoll / watch | 9928 | 0.24 | 3.04 | 17.57 | 103.95 |
| redis/redis / epoll / pubsub | 5097 | 0.21 | 3.41 | 25.71 | 426.74 |
| redis/redis / epoll / pubsub-slow | 1426 | 0.18 | 2.86 | 19.87 | 234.93 |
| redis/redis / epoll / pipe-retry | 10368 | 4.68 | 20.71 | 74.41 | 477.58 |
| redis/redis / epoll / pipe-release | 10194 | 0.17 | 1.55 | 9.57 | 194.15 |
| redis/redis / epoll / pipe-twice | 248 | 0.19 | 3.59 | 50.42 | 90.86 |
| redis/redis / std / tx | 1796 | 1.04 | 7.97 | 34.28 | 120.11 |
| redis/redis / std / watch | 2155 | 1.14 | 9.77 | 79.26 | 328.26 |
| redis/redis / std / pubsub | 13894 | 1.15 | 7.34 | 59.86 | 929.33 |
| redis/redis / std / pubsub-slow | 3139 | 1.04 | 4.71 | 38.03 | 538.69 |
| redis/redis / std / pipe-retry | 3055 | 29.88 | 132.85 | 290.34 | 513.84 |
| redis/redis / std / pipe-release | 3022 | 1.12 | 6.70 | 34.58 | 237.60 |
| redis/redis / std / pipe-twice | 340 | 0.05 | 3.63 | 45.05 | 224.05 |
| redis/redis / unstarted / tx | 5961 | 0.86 | 2.48 | 11.11 | 77.19 |
| redis/redis / unstarted / watch | 7807 | 1.02 | 4.38 | 16.05 | 121.60 |
| redis/redis / unstarted / pubsub | 68157 | 0.62 | 2.51 | 10.31 | 154.62 |
| redis/redis / unstarted / pubsub-slow | 9635 | 0.91 | 2.53 | 11.80 | 164.95 |
| redis/redis / unstarted / pipe-retry | 10739 | 7.44 | 22.43 | 63.49 | 234.22 |
| redis/redis / unstarted / pipe-release | 10829 | 0.92 | 1.95 | 7.05 | 126.64 |
| redis/redis / unstarted / pipe-twice | 389 | 0.11 | 1.58 | 10.55 | 34.51 |
| redis/valkey / bare / tx | 5581 | 0.91 | 3.59 | 13.30 | 56.26 |
| redis/valkey / bare / watch | 6852 | 1.07 | 4.66 | 25.83 | 255.71 |
| redis/valkey / bare / pipe-retry | 8102 | 12.83 | 53.24 | 171.78 | 556.48 |
| redis/valkey / bare / pipe-release | 8037 | 0.98 | 2.96 | 12.29 | 170.53 |
| redis/valkey / epoll / tx | 2162 | 0.26 | 3.96 | 76.42 | 565.25 |
| redis/valkey / epoll / watch | 2978 | 0.34 | 6.65 | 102.66 | 749.89 |
| redis/valkey / epoll / pipe-retry | 3485 | 10.69 | 79.83 | 326.33 | 953.78 |
| redis/valkey / epoll / pipe-release | 3386 | 0.24 | 2.91 | 33.70 | 381.28 |
| redis/valkey / std / tx | 1604 | 1.03 | 8.15 | 55.61 | 236.42 |
| redis/valkey / std / watch | 1835 | 1.27 | 12.41 | 99.31 | 381.55 |
| redis/valkey / std / pipe-retry | 2517 | 46.16 | 154.24 | 307.32 | 476.68 |
| redis/valkey / std / pipe-release | 2537 | 1.24 | 8.26 | 35.77 | 219.64 |
| redis/valkey / unstarted / tx | 5101 | 0.92 | 3.99 | 19.17 | 170.24 |
| redis/valkey / unstarted / watch | 6186 | 1.07 | 5.25 | 37.33 | 333.40 |
| redis/valkey / unstarted / pipe-retry | 7757 | 13.23 | 55.72 | 175.66 | 421.06 |
| redis/valkey / unstarted / pipe-release | 7726 | 0.99 | 3.24 | 13.29 | 172.94 |
| rediscluster / bare / tx | 4112 | 1.12 | 4.96 | 40.61 | 290.31 |
| rediscluster / epoll / tx | 3113 | 0.21 | 4.43 | 82.47 | 610.97 |
| rediscluster / unstarted / tx | 4397 | 1.13 | 5.18 | 39.07 | 202.56 |

## Same-worker canary (hang-class runs: a generous-deadline SELECT on the same worker while the others are cancelled)

- `pg-native-bare-pb-norace`:  calls=2954 slow(>1s)=0 errors=0 max_ms=407.2
- `pg-native-bare-pb-race`:  calls=1745 slow(>1s)=3 errors=0 max_ms=6857.4
- `pg-native-epoll-pb-norace`:  calls=4448 slow(>1s)=0 errors=0 max_ms=942.6
- `pg-native-epoll-pb-race`:  calls=4329 slow(>1s)=0 errors=0 max_ms=696.2
- `pg-native-epoll-pc-norace`:  calls=23909 slow(>1s)=0 errors=0 max_ms=270.1
- `pg-native-epoll-pc-race`:  calls=16836 slow(>1s)=0 errors=0 max_ms=840.2
- `pg-native-unstarted-pb-race`:  calls=12 slow(>1s)=11 errors=11 max_ms=10238.6

## Outcome signatures and error classes (top per kind)

- `pg-native-bare-pa` [tx] 9 x tight=true: celeris-postgres: commit unexpectedly resulted in rollback
- `pg-native-bare-pa` [m-2then3] 9381 x outcome m-#then#: cols=# scanErr
- `pg-native-bare-pa` [m-same] 7557 x outcome m-same: cols=# row#[a] row#[b]
- `pg-native-bare-pa` [m-set-select] 7851 x outcome m-set-select: cols=# row#[h]
- `pg-native-bare-pa` [m-select-update] 6437 x outcome m-select-update: cols=# row#[a]
- `pg-native-bare-pa` [m-update-select] 6313 x outcome m-update-select: cols=# row#[a]
- `pg-native-bare-pa` [m-insert-select] 7527 x outcome m-insert-select: cols=# row#[a]
- `pg-native-bare-pa` [m-select-insert] 7794 x outcome m-select-insert: cols=# row#[a]
- `pg-native-epoll-pa` [m-2then3] 1412 x outcome m-#then#: cols=# scanErr
- `pg-native-epoll-pa` [m-same] 1056 x outcome m-same: cols=# row#[a] row#[b]
- `pg-native-epoll-pa` [m-set-select] 1116 x outcome m-set-select: cols=# row#[h]
- `pg-native-epoll-pa` [m-select-update] 1055 x outcome m-select-update: cols=# row#[a]
- `pg-native-epoll-pa` [m-update-select] 1086 x outcome m-update-select: cols=# row#[a]
- `pg-native-epoll-pa` [m-insert-select] 1132 x outcome m-insert-select: cols=# row#[a]
- `pg-native-epoll-pa` [m-select-insert] 1086 x outcome m-select-insert: cols=# row#[a]
- `pg-native-std-pa` [simple] 14 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-std-pa` [ext-cached] 13 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-std-pa` [ext-unnamed] 20 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-std-pa` [rows-small] 16 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-std-pa` [batch] 10 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-std-pa` [tx] 6 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-std-pa` [tx] 1 x tight=true: ERROR: current transaction is aborted, commands ignored until end of transaction block (SQLSTATE ##P##)
- `pg-native-std-pa` [m-2then3] 705 x outcome m-#then#: cols=# scanErr
- `pg-native-std-pa` [m-2then3] 5 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-std-pa` [m-same] 729 x outcome m-same: cols=# row#[a] row#[b]
- `pg-native-std-pa` [m-same] 5 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-std-pa` [m-set-select] 726 x outcome m-set-select: cols=# row#[h]
- `pg-native-std-pa` [m-set-select] 3 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-std-pa` [m-select-update] 700 x outcome m-select-update: cols=# row#[a]
- `pg-native-std-pa` [m-select-update] 14 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-std-pa` [m-update-select] 622 x outcome m-update-select: cols=# row#[a]
- `pg-native-std-pa` [m-update-select] 15 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-std-pa` [m-insert-select] 719 x outcome m-insert-select: cols=# row#[a]
- `pg-native-std-pa` [m-insert-select] 4 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-std-pa` [m-select-insert] 686 x outcome m-select-insert: cols=# row#[a]
- `pg-native-std-pa` [m-select-insert] 4 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-std-pa` [m-exec-selects] 1 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-std-pa` [copyto] 36 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-std-pb` [rows-stream] 53 x generous-ctx-fail: context deadline exceeded
- `pg-native-std-pb` [rows-stream] 1 x tight=false: celeris-postgres: connection closed
- `pg-native-unstarted-pa` [simple] 31 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-unstarted-pa` [ext-cached] 22 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-unstarted-pa` [ext-unnamed] 51 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-unstarted-pa` [rows-small] 48 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-unstarted-pa` [batch] 6 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-unstarted-pa` [tx] 16 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-unstarted-pa` [tx] 1 x tight=true: ERROR: current transaction is aborted, commands ignored until end of transaction block (SQLSTATE ##P##)
- `pg-native-unstarted-pa` [m-2then3] 1389 x outcome m-#then#: cols=# scanErr
- `pg-native-unstarted-pa` [m-2then3] 10 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-unstarted-pa` [m-same] 1540 x outcome m-same: cols=# row#[a] row#[b]
- `pg-native-unstarted-pa` [m-same] 10 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-unstarted-pa` [m-set-select] 1668 x outcome m-set-select: cols=# row#[h]
- `pg-native-unstarted-pa` [m-set-select] 7 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-unstarted-pa` [m-select-update] 1525 x outcome m-select-update: cols=# row#[a]
- `pg-native-unstarted-pa` [m-select-update] 25 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-unstarted-pa` [m-update-select] 1665 x outcome m-update-select: cols=# row#[a]
- `pg-native-unstarted-pa` [m-update-select] 20 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-unstarted-pa` [m-insert-select] 1712 x outcome m-insert-select: cols=# row#[a]
- `pg-native-unstarted-pa` [m-insert-select] 6 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-unstarted-pa` [m-select-insert] 1639 x outcome m-select-insert: cols=# row#[a]
- `pg-native-unstarted-pa` [m-select-insert] 7 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-unstarted-pa` [m-exec-selects] 3 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-unstarted-pa` [copyto] 82 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-native-unstarted-pb` [hang] 4 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sql-bare-pa` [simple] 85 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sql-bare-pa` [ext-cached] 90 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sql-bare-pa` [ext-unnamed] 101 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sql-bare-pa` [rows-small] 137 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sql-bare-pa` [batch] 33 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sql-bare-pa` [tx] 105 x tight=true: sql: transaction has already been committed or rolled back
- `pg-sql-bare-pa` [tx] 33 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sql-bare-pa` [tx] 6 x tight=true: ERROR: current transaction is aborted, commands ignored until end of transaction block (SQLSTATE ##P##)
- `pg-sql-bare-pa` [m-2then3] 3800 x outcome m-#then#: cols=# scanErr
- `pg-sql-bare-pa` [m-2then3] 25 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sql-bare-pa` [m-same] 3706 x outcome m-same: cols=# row#[a] row#[b]
- `pg-sql-bare-pa` [m-same] 17 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sql-bare-pa` [m-set-select] 4398 x outcome m-set-select: cols=# row#[h]
- `pg-sql-bare-pa` [m-set-select] 9 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sql-bare-pa` [m-select-update] 3693 x outcome m-select-update: cols=# row#[a]
- `pg-sql-bare-pa` [m-select-update] 96 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sql-bare-pa` [m-update-select] 3714 x outcome m-update-select: cols=# row#[a]
- `pg-sql-bare-pa` [m-update-select] 94 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sql-bare-pa` [m-insert-select] 4146 x outcome m-insert-select: cols=# row#[a]
- `pg-sql-bare-pa` [m-insert-select] 28 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sql-bare-pa` [m-select-insert] 4171 x outcome m-select-insert: cols=# row#[a]
- `pg-sql-bare-pa` [m-select-insert] 21 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sql-bare-pa` [m-exec-selects] 13 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sql-bare-pa` [resetsession] 16 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sql-bare-pb` [hang] 35 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sqlreg-bare-pa` [simple] 86 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sqlreg-bare-pa` [ext-cached] 63 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sqlreg-bare-pa` [ext-unnamed] 106 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sqlreg-bare-pa` [rows-small] 122 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sqlreg-bare-pa` [batch] 38 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sqlreg-bare-pa` [tx] 109 x tight=true: sql: transaction has already been committed or rolled back
- `pg-sqlreg-bare-pa` [tx] 28 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sqlreg-bare-pa` [tx] 2 x tight=true: ERROR: current transaction is aborted, commands ignored until end of transaction block (SQLSTATE ##P##)
- `pg-sqlreg-bare-pa` [m-2then3] 3788 x outcome m-#then#: cols=# scanErr
- `pg-sqlreg-bare-pa` [m-2then3] 15 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sqlreg-bare-pa` [m-same] 3798 x outcome m-same: cols=# row#[a] row#[b]
- `pg-sqlreg-bare-pa` [m-same] 18 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sqlreg-bare-pa` [m-set-select] 4456 x outcome m-set-select: cols=# row#[h]
- `pg-sqlreg-bare-pa` [m-set-select] 3 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sqlreg-bare-pa` [m-select-update] 3862 x outcome m-select-update: cols=# row#[a]
- `pg-sqlreg-bare-pa` [m-select-update] 70 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sqlreg-bare-pa` [m-update-select] 3749 x outcome m-update-select: cols=# row#[a]
- `pg-sqlreg-bare-pa` [m-update-select] 95 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sqlreg-bare-pa` [m-insert-select] 4300 x outcome m-insert-select: cols=# row#[a]
- `pg-sqlreg-bare-pa` [m-insert-select] 14 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sqlreg-bare-pa` [m-select-insert] 4255 x outcome m-select-insert: cols=# row#[a]
- `pg-sqlreg-bare-pa` [m-select-insert] 21 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sqlreg-bare-pa` [m-exec-selects] 6 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sqlreg-bare-pa` [resetsession] 17 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `pg-sqlreg-bare-pb` [hang] 5 x tight=true: ERROR: canceling statement due to user request (SQLSTATE #####)
- `redis-redis-adaptive-g2` [pubsub] 30 x generous-ctx-fail: context deadline exceeded
- `redis-redis-bare-g2` [pubsub] 1 x generous-ctx-fail: context deadline exceeded
- `redis-redis-bare-g4` [pipe-twice] 400 x pipe-twice second Exec error: context deadline exceeded
- `redis-redis-epoll-g2` [pubsub] 14 x generous-ctx-fail: context deadline exceeded
- `redis-redis-epoll-g4` [pipe-twice] 247 x pipe-twice second Exec error: context deadline exceeded: read tcp ###.##.#.##:#####->###.##.#.#:####: i/o timeout
- `redis-redis-std-g4` [pipe-twice] 376 x pipe-twice second Exec error: context deadline exceeded
- `redis-redis-unstarted-g4` [pipe-twice] 400 x pipe-twice second Exec error: context deadline exceeded

## Runs

| run | rc | engine | calls | secs | harness-artifact races excluded |
|---|---|---|---|---|---|
| mc-binary-adaptive-norace | 0 | adaptive_(eventLoopProvider=true) | 896310 | 100 | 0 |
| mc-binary-adaptive-race | 0 | adaptive_(eventLoopProvider=true) | 200000 | 65 | 0 |
| mc-binary-bare-norace | 0 | none | 1000000 | 68 | 0 |
| mc-binary-bare-race | 0 | none | 200000 | 55 | 0 |
| mc-binary-epoll-norace | 0 | epoll_(eventLoopProvider=true) | 1000000 | 97 | 0 |
| mc-binary-epoll-race | 0 | epoll_(eventLoopProvider=true) | 200000 | 61 | 0 |
| mc-binary-std-norace | 0 | std_(eventLoopProvider=false) | 1000000 | 57 | 0 |
| mc-binary-std-race | 1 | std_(eventLoopProvider=false) | 200000 | 67 | 0 |
| mc-binary-unstarted-norace | 1 | epoll-unstarted | 1000000 | 55 | 0 |
| mc-binary-unstarted-race | 1 | epoll-unstarted | 200000 | 23 | 0 |
| mc-text-adaptive-norace | 0 | adaptive_(eventLoopProvider=true) | 978716 | 100 | 0 |
| mc-text-adaptive-race | 0 | adaptive_(eventLoopProvider=true) | 166077 | 80 | 0 |
| mc-text-bare-norace | 0 | none | 966255 | 100 | 0 |
| mc-text-bare-race | 0 | none | 200000 | 35 | 0 |
| mc-text-epoll-norace | 0 | epoll_(eventLoopProvider=true) | 434294 | 100 | 0 |
| mc-text-epoll-race | 1 | epoll_(eventLoopProvider=true) | 193661 | 80 | 1 |
| mc-text-std-norace | 1 | std_(eventLoopProvider=false) | 382358 | 100 | 0 |
| mc-text-std-race | 1 | std_(eventLoopProvider=false) | 129166 | 80 | 0 |
| mc-text-unstarted-norace | 1 | epoll-unstarted | 1000000 | 84 | 0 |
| mc-text-unstarted-race | 1 | epoll-unstarted | 200000 | 49 | 0 |
| pg-native-bare-pa-norace | 1 | none | 252144 | 200 | 0 |
| pg-native-bare-pa-race | 1 | none | 85870 | 120 | 0 |
| pg-native-bare-pb-norace | 0 | none | 7829 | 61 | 0 |
| pg-native-bare-pb-race | 3 | none | 1906 | 64 | 0 |
| pg-native-bare-pc-norace | 3 | none | 65 | 95 | 0 |
| pg-native-bare-pc-race | 3 | none | 78 | 95 | 0 |
| pg-native-epoll-pa-norace | 1 | epoll_(eventLoopProvider=true) | 37113 | 200 | 0 |
| pg-native-epoll-pa-race | 1 | epoll_(eventLoopProvider=true) | 17104 | 120 | 0 |
| pg-native-epoll-pb-norace | 0 | epoll_(eventLoopProvider=true) | 3085 | 60 | 0 |
| pg-native-epoll-pb-race | 3 | epoll_(eventLoopProvider=true) | 685 | 67 | 0 |
| pg-native-epoll-pc-norace | 3 | epoll_(eventLoopProvider=true) | 19 | 85 | 0 |
| pg-native-epoll-pc-race | 3 | epoll_(eventLoopProvider=true) | 54 | 85 | 0 |
| pg-native-std-pa-norace | 1 | std_(eventLoopProvider=false) | 24187 | 200 | 0 |
| pg-native-std-pa-race | 1 | std_(eventLoopProvider=false) | 21057 | 120 | 0 |
| pg-native-std-pb-norace | 3 | std_(eventLoopProvider=false) | 323 | 100 | 0 |
| pg-native-std-pb-race | 3 | std_(eventLoopProvider=false) | 180 | 101 | 0 |
| pg-native-std-pc-norace | 3 | std_(eventLoopProvider=false) | 61 | 95 | 0 |
| pg-native-std-pc-race | 3 | std_(eventLoopProvider=false) | 71 | 95 | 0 |
| pg-native-unstarted-pa-norace | 1 | epoll-unstarted | 51050 | 200 | 0 |
| pg-native-unstarted-pa-race | 1 | epoll-unstarted | 51510 | 120 | 0 |
| pg-native-unstarted-pb-norace | 3 | epoll-unstarted | 67 | 115 | 0 |
| pg-native-unstarted-pb-race | 3 | epoll-unstarted | 181 | 112 | 1 |
| pg-native-unstarted-pc-norace | 3 | epoll-unstarted | 81 | 95 | 0 |
| pg-native-unstarted-pc-race | 3 | epoll-unstarted | 91 | 95 | 0 |
| pg-sql-bare-pa-norace | 1 | none | 130606 | 200 | 0 |
| pg-sql-bare-pa-race | 1 | none | 63181 | 120 | 0 |
| pg-sql-bare-pb-norace | 3 | none | 143 | 115 | 0 |
| pg-sql-bare-pb-race | 3 | none | 78 | 115 | 0 |
| pg-sqlreg-bare-pa-norace | 1 | none | 132555 | 200 | 0 |
| pg-sqlreg-bare-pa-race | 1 | none | 62321 | 120 | 0 |
| pg-sqlreg-bare-pb-norace | 3 | none | 44 | 115 | 0 |
| pg-sqlreg-bare-pb-race | 3 | none | 183 | 115 | 0 |
| redis-redis-adaptive-g1-norace | 0 | adaptive_(eventLoopProvider=true) | 30831 | 100 | 0 |
| redis-redis-adaptive-g1-race | 1 | adaptive_(eventLoopProvider=true) | 12318 | 80 | 0 |
| redis-redis-adaptive-g2-norace | 0 | adaptive_(eventLoopProvider=true) | 22147 | 103 | 0 |
| redis-redis-adaptive-g2-race | 0 | adaptive_(eventLoopProvider=true) | 4517 | 83 | 0 |
| redis-redis-adaptive-g3-norace | 0 | adaptive_(eventLoopProvider=true) | 32922 | 100 | 0 |
| redis-redis-adaptive-g3-race | 0 | adaptive_(eventLoopProvider=true) | 6606 | 80 | 0 |
| redis-redis-bare-g1-norace | 0 | none | 244409 | 100 | 0 |
| redis-redis-bare-g1-race | 1 | none | 107937 | 80 | 0 |
| redis-redis-bare-g2-norace | 0 | none | 710110 | 100 | 0 |
| redis-redis-bare-g2-race | 0 | none | 154550 | 80 | 0 |
| redis-redis-bare-g3-norace | 0 | none | 371179 | 100 | 0 |
| redis-redis-bare-g3-race | 1 | none | 68105 | 80 | 0 |
| redis-redis-bare-g4-norace | 0 | none | 743 | 101 | 0 |
| redis-redis-bare-g4-race | 0 | none | 607 | 82 | 0 |
| redis-redis-epoll-g1-norace | 0 | epoll_(eventLoopProvider=true) | 95570 | 100 | 0 |
| redis-redis-epoll-g1-race | 1 | epoll_(eventLoopProvider=true) | 22796 | 80 | 1 |
| redis-redis-epoll-g2-norace | 0 | epoll_(eventLoopProvider=true) | 24011 | 102 | 0 |
| redis-redis-epoll-g2-race | 0 | epoll_(eventLoopProvider=true) | 3055 | 83 | 0 |
| redis-redis-epoll-g3-norace | 0 | epoll_(eventLoopProvider=true) | 118537 | 100 | 0 |
| redis-redis-epoll-g3-race | 0 | epoll_(eventLoopProvider=true) | 13472 | 80 | 0 |
| redis-redis-epoll-g4-norace | 0 | epoll_(eventLoopProvider=true) | 495 | 103 | 0 |
| redis-redis-epoll-g4-race | 1 | epoll_(eventLoopProvider=true) | 356 | 84 | 1 |
| redis-redis-std-g1-norace | 0 | std_(eventLoopProvider=false) | 44648 | 100 | 0 |
| redis-redis-std-g1-race | 1 | std_(eventLoopProvider=false) | 32378 | 80 | 0 |
| redis-redis-std-g2-norace | 0 | std_(eventLoopProvider=false) | 106446 | 100 | 0 |
| redis-redis-std-g2-race | 0 | std_(eventLoopProvider=false) | 20815 | 80 | 0 |
| redis-redis-std-g3-norace | 1 | std_(eventLoopProvider=false) | 59706 | 100 | 0 |
| redis-redis-std-g3-race | 1 | std_(eventLoopProvider=false) | 22634 | 80 | 0 |
| redis-redis-std-g4-norace | 0 | std_(eventLoopProvider=false) | 716 | 102 | 0 |
| redis-redis-std-g4-race | 0 | std_(eventLoopProvider=false) | 601 | 82 | 0 |
| redis-redis-unstarted-g1-norace | 0 | epoll-unstarted | 281799 | 100 | 0 |
| redis-redis-unstarted-g1-race | 1 | epoll-unstarted | 64254 | 80 | 0 |
| redis-redis-unstarted-g2-norace | 0 | epoll-unstarted | 725782 | 100 | 0 |
| redis-redis-unstarted-g2-race | 0 | epoll-unstarted | 106572 | 80 | 0 |
| redis-redis-unstarted-g3-norace | 0 | epoll-unstarted | 433721 | 100 | 0 |
| redis-redis-unstarted-g3-race | 1 | epoll-unstarted | 39157 | 80 | 0 |
| redis-redis-unstarted-g4-norace | 0 | epoll-unstarted | 789 | 101 | 0 |
| redis-redis-unstarted-g4-race | 0 | epoll-unstarted | 628 | 82 | 0 |
| redis-valkey-bare-g1-norace | 0 | none | 140058 | 100 | 0 |
| redis-valkey-bare-g1-race | 1 | none | 34109 | 80 | 0 |
| redis-valkey-bare-g3-norace | 0 | none | 197930 | 100 | 0 |
| redis-valkey-bare-g3-race | 1 | none | 21200 | 80 | 0 |
| redis-valkey-epoll-g1-norace | 0 | epoll_(eventLoopProvider=true) | 27008 | 100 | 0 |
| redis-valkey-epoll-g1-race | 1 | epoll_(eventLoopProvider=true) | 23931 | 81 | 0 |
| redis-valkey-epoll-g3-norace | 0 | epoll_(eventLoopProvider=true) | 33584 | 100 | 0 |
| redis-valkey-epoll-g3-race | 0 | epoll_(eventLoopProvider=true) | 10651 | 80 | 0 |
| redis-valkey-std-g1-norace | 0 | std_(eventLoopProvider=false) | 25634 | 100 | 0 |
| redis-valkey-std-g1-race | 1 | std_(eventLoopProvider=false) | 12535 | 80 | 0 |
| redis-valkey-std-g3-norace | 0 | std_(eventLoopProvider=false) | 35849 | 100 | 0 |
| redis-valkey-std-g3-race | 1 | std_(eventLoopProvider=false) | 5890 | 80 | 0 |
| redis-valkey-unstarted-g1-norace | 0 | epoll-unstarted | 101611 | 100 | 0 |
| redis-valkey-unstarted-g1-race | 1 | epoll-unstarted | 30427 | 80 | 0 |
| redis-valkey-unstarted-g3-norace | 0 | epoll-unstarted | 190118 | 100 | 0 |
| redis-valkey-unstarted-g3-race | 1 | epoll-unstarted | 24140 | 80 | 0 |
| rediscluster-bare-g1-norace | 0 | none | 120219 | 100 | 0 |
| rediscluster-bare-g1-race | 1 | none | 30524 | 80 | 0 |
| rediscluster-epoll-g1-norace | 0 | epoll_(eventLoopProvider=true) | 39123 | 100 | 0 |
| rediscluster-epoll-g1-race | 1 | epoll_(eventLoopProvider=true) | 25098 | 80 | 1 |
| rediscluster-unstarted-g1-norace | 0 | epoll-unstarted | 105487 | 100 | 0 |
| rediscluster-unstarted-g1-race | 1 | epoll-unstarted | 29569 | 80 | 0 |
