潜行关卡上线后，守卫的警觉表现很不稳定：同一名玩家蹲在货箱边缘，有的守卫完全没反应，有的守卫瞬间进入战斗；玩家在掩体后敲击地面引怪，警觉条反而在相邻两帧里跳回平静，值班同学从录屏里看到档位反复闪烁。相关实现落在 `gsb/batch50-go-game-dev-01` 的 `stealth_perception_tracker.go`，类型 `StealthPerceptionTracker`，包名 `task`，测试以同一模块路径导入。

关键签名：

```go
NewStealthPerceptionTracker(cfg PerceptionConfig) *StealthPerceptionTracker
AddObserver(id string, pos Vec3, facing, fov float64) error
AddTarget(id string, pos Vec3, stealth float64) error
Move(id string, pos Vec3) error
EmitNoise(targetID string, loudness float64) error
SetOcclusion(observerID, targetID string, factor float64) error
Tick(dt float64) ([]Alert, error)
Visibility(observerID, targetID string) float64
Tier(observerID string) Tier
VisibleTargets(observerID string) []string
Alerts() []Alert
Snapshot() ([]byte, error)
Restore(data []byte) error
```

处理口径：

1. 观察者或目标标识为空白、视野角不在 0 到 180 度之间、潜行系数不在 0 到 1 之间、遮挡系数与噪声强度越界，都要返回对应拒绝错误，且不写入任何状态；重复注册同一标识返回已存在错误。
2. 观察者总数与每个观察者的目标数受配置硬顶限制，超限返回上限错误，不能被绕过后继续累积。
3. 朝向以度为单位，0 度指向 X 轴正方向，视野角以朝向为中线；目标在视锥外不累积可见度。
4. 目标在视锥内时按距离、遮挡系数与潜行系数累积可见度，结果始终落在 0 到 1；距离越近累积越快。遮挡系数介于 0 和 1 之间时按部分可见累积，遮挡边缘既不能直接归零，也不能直接满值。
5. 目标离开视野后按配置衰减率回落，最低为零，不能一帧直接跳到零。
6. 噪声把可见度下限抬高，强度受潜行系数削弱且不超过 1；同一帧对同一目标多次上报噪声只取最大值，不叠加，也不重复触发警觉上报。
7. 每帧按观察者标识、目标标识升序处理观察者目标对，最多处理配置规定的对数，剩余对顺延到下一帧，未处理的对本帧数值不得变化。
8. 可见度首次跨过警觉阈值时产生一条告警，同一对在同一档位持续期间不重复上报；告警条数受上限约束，超出淘汰最旧，Alerts 返回累计告警列表。
9. Tier 返回该观察者所有目标中的最高档位；档位下降需要低于阈值再减滞回余量，阈值附近不来回抖动。
10. dt 必须为正，否则返回帧长错误；Tick 返回本帧新产生的告警。
11. Snapshot 覆盖观察者、目标、可见度、遮挡、噪声、档位与告警；Restore 整份替换，损坏数据返回快照错误且不破坏现有状态。

并发与恢复约束：Visibility、Tier、Alerts 会被渲染线程与 AI 线程同时读取，Tick 与读取之间必须原子，不能读到半更新的可见度表；同一目标持续在视野内时，并发读取得到的可见度不得回退；快照恢复全成或全不成。容量同时覆盖观察者数、每观察者目标数、每帧对数与告警条数，不能靠无限追加绕过。

验收时在包目录执行 `go test ./...`，现有测试全部通过；不得修改测试、跳过用例或按固定坐标写死结果。并发读取与重启恢复请自行构造场景核验，只做本地实现。
