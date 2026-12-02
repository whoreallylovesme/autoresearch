package research

func SetAfterToolDispatchForTest(runtime *Runtime, hook func(string)) {
	runtime.afterToolDispatch = hook
}
