# Bug Reproduction

## 包的性质

当前 test_model_fix 保存的是被测模型修复后的结果源码，不是初始含 Bug 源码。要复现原始缺陷，必须检出下面固定的 parent SHA；不要在当前修复结果源码上期待重新出现修复前失败。生成系统使用的可信验证补丁和完整验证日志仅在本地留存，不提交到结果分支。

## 问题现象

我们给 arcticfreight 配了 ARCTICFREIGHT_DATA_PATH 做状态落盘，结果每次重启，之前锁的舱位、确认的冷藏电源、温度记录全没了，等于从零开始重新录。

```
$ curl -s -X POST localhost:51108/api/voyages -d @voyage.json
{"id":"voyage-1","vessel_name":"MV Arctic Star",...,"total_reefer_slots":10,"booked_reefer_slots":0,...}

$ curl -s -X POST localhost:51108/api/bookings -d @booking.json
{"id":"booking-2","request_id":"ops-1","voyage_id":"voyage-1",...,"status":"locked",...}

$ ls -l $ARCTICFREIGHT_DATA_PATH
-rw-r--r-- 1 ops ops 0 Aug 17 06:59 /data/state.json
$ wc -c $ARCTICFREIGHT_DATA_PATH
0 /data/state.json

$ docker restart af && curl -s localhost:51108/api/voyages
[]
$ curl -s -o /dev/null -w '%{http_code}\n' localhost:51108/api/bookings/booking-2
404
```

文件确实建出来了，但是 0 字节。所有接口都返回 2xx，服务端日志里一条报错都没有，看着像写成功了。重启之后 voyage 列表直接是空数组，booking 也查不到了。数据量小的时候整份状态全丢，写得多一点也只剩前面一截、后面是断的。

落盘函数返回成功就应该意味着快照已经真的写进文件了。麻烦帮我修掉，让状态真正落到磁盘上、重启后 voyage / booking / 温控记录 / 交接单都还在。已有测试跑一遍不要有回归。

## 含 Bug 版本

- 仓库：11DingKing/goDing-01
- 仓库地址：https://github.com/11DingKing/goDing-01.git
- parent SHA：ca8f49a525e920911625d9c8aa1691a2450eb64a

## 复现步骤

```bash
git clone -- https://github.com/11DingKing/goDing-01.git bug-repro
cd bug-repro
git checkout --detach ca8f49a525e920911625d9c8aa1691a2450eb64a
go test ./internal/store/ ./internal/app/ -run "TestSave|TestStateSurvivesReload|TestServiceStateSurvivesRestart" -count=1 -timeout=120s
```

## 双架构完整错误信息

### linux/amd64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/store/ ./internal/app/ -run "TestSave|TestStateSurvivesReload|TestServiceStateSurvivesRestart" -count=1 -timeout=120s
--- FAIL: TestSaveProducesReadableStateFile (0.01s)
    store_test.go:68: state file is empty after Save
--- FAIL: TestStateSurvivesReload (0.00s)
    store_test.go:94: voyage lost after reload
--- FAIL: TestSaveOverwritesPreviousState (0.00s)
    store_test.go:133: expected 2 voyages after reload, got 0
--- FAIL: TestSaveCreatesMissingDirectory (0.00s)
    store_test.go:149: state file created but empty
FAIL
FAIL	arcticfreight/internal/store	0.050s
--- FAIL: TestServiceStateSurvivesRestart (0.02s)
    persistence_test.go:50: voyage lost after restart: voyage voyage-1 not found
--- FAIL: TestServiceStateSurvivesRestartAfterDischarge (0.00s)
    persistence_test.go:117: booking lost after restart: booking booking-2 not found
FAIL
FAIL	arcticfreight/internal/app	0.051s
FAIL

```

stderr：

```text
(empty)
```

### linux/arm64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/store/ ./internal/app/ -run "TestSave|TestStateSurvivesReload|TestServiceStateSurvivesRestart" -count=1 -timeout=120s
--- FAIL: TestSaveProducesReadableStateFile (0.00s)
    store_test.go:68: state file is empty after Save
--- FAIL: TestStateSurvivesReload (0.00s)
    store_test.go:94: voyage lost after reload
--- FAIL: TestSaveOverwritesPreviousState (0.00s)
    store_test.go:133: expected 2 voyages after reload, got 0
--- FAIL: TestSaveCreatesMissingDirectory (0.00s)
    store_test.go:149: state file created but empty
FAIL
FAIL	arcticfreight/internal/store	0.006s
--- FAIL: TestServiceStateSurvivesRestart (0.00s)
    persistence_test.go:50: voyage lost after restart: voyage voyage-1 not found
--- FAIL: TestServiceStateSurvivesRestartAfterDischarge (0.00s)
    persistence_test.go:117: booking lost after restart: booking booking-2 not found
FAIL
FAIL	arcticfreight/internal/app	0.006s
FAIL

```

stderr：

```text
(empty)
```

## 通过条件

定向测试与全量回归在 linux/amd64、linux/arm64 双架构下均通过。
落盘调用返回后，状态文件是合法 JSON，包含 voyages / bookings / temp_logs / handovers 四个区段与刚写入的业务数据；少量数据时文件不得为 0 字节。
用同一路径重新打开 store 能读回 voyage 的已订舱位数、booking 状态与冷藏电源、温度读数、交接单；卸货后重启仍能完成交接。
重复落盘不残留旧内容；目标目录缺失时自动创建；落盘完成后目录里不得残留临时文件。
dataPath 为空时保持纯内存行为不变。
不得放宽或删除既有断言，不得改测试来迁就实现。
