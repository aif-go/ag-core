package ag_conf

// NewTestBinderFromMap 创建用于单元测试的轻量配置环境与只读绑定器（不启动 WatcherManager）。
func NewTestBinderFromMap(props map[string]any) (IConfigurableEnvironment, IBinder, error) {
	env, err := NewStandardEnvironment()
	if err != nil {
		return nil, nil, err
	}
	if len(props) > 0 {
		ps := &MapPropertySource{
			NamedPropertySource: NamedPropertySource{Name: "[TEST]-map"},
			Source:              props,
		}
		env.GetPropertySources().AddFirst(ps)
	}
	binder := NewConfigurationPropertiesBinderWithWatcher(env, nil)
	return env, binder, nil
}
