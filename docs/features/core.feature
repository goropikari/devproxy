# language: ja
機能: 複数アプリの動的ターゲット切り替え

  devproxy を利用する開発者として
  複数アプリケーションのターゲットを独立して切り替えたい
  そうすることでローカルの複雑なマイクロサービス環境を管理しやすくなる

  背景:
    前提 devproxy システムが起動している
    かつ "targets.json" に次の設定がある:
      """
      {
        "apps": {
          "app_a": {
            "listen_port": 8080,
            "active_target": "a1",
            "targets": [
              { "name": "a1", "host": "host.docker.internal", "port": 3001 },
              { "name": "a2", "host": "host.docker.internal", "port": 3002 }
            ]
          },
          "app_b": {
            "listen_port": 8081,
            "active_target": "b1",
            "targets": [
              { "name": "b1", "host": "host.docker.internal", "port": 4001 },
              { "name": "b2", "host": "host.docker.internal", "port": 4002 }
            ]
          }
        }
      }
      """

  シナリオ: App A の切り替えが App B に影響しない
    前提 App A は "a1" にルーティングしている
    かつ App B は "b1" にルーティングしている
    もし "/api/switch" に次のペイロードで POST リクエストを送る:
      """
      { "app_name": "app_a", "target": "a2" }
      """
    ならば App A は "a2" にルーティングされる
    かつ App B は引き続き "b1" にルーティングされる
    かつ "targets.json" の "app_a.active_target" は "a2" に更新される
    かつ Envoy 設定の listener_app_a 向けクラスタが更新される

  シナリオ: App B を独立して切り替える
    前提 App A は "a2" にルーティングしている
    かつ App B は "b1" にルーティングしている
    もし "/api/switch" に次のペイロードで POST リクエストを送る:
      """
      { "app_name": "app_b", "target": "b2" }
      """
    ならば App B は "b2" にルーティングされる
    かつ App A は引き続き "a2" にルーティングされる

  シナリオ: 特定アプリにターゲットを追加する
    もし "/api/targets" に次のペイロードで POST リクエストを送る:
      """
      {
        "app_name": "app_a",
        "target": { "name": "a3", "host": "host.docker.internal", "port": 3003 }
      }
      """
    ならば "targets.json" の "app_a" 配下にターゲット "a3" が含まれる
    かつ Envoy 設定にクラスタ "app_a.a3" が含まれる

  シナリオ: 新しいアプリを作成する
    もし "/api/apps" に次のペイロードで POST リクエストを送る:
      """
      {
        "app_name": "app_c",
        "config": {
          "listen_port": 8082,
          "active_target": "",
          "targets": []
        }
      }
      """
    ならば "targets.json" の "apps" に "app_c" が含まれる
    かつ "targets.json" の "app_c.listen_port" は 8082 である

  シナリオ: listen_port が重複するアプリ作成は拒否される
    もし "/api/apps" に次のペイロードで POST リクエストを送る:
      """
      {
        "app_name": "app_dup",
        "config": {
          "listen_port": 8080,
          "active_target": "",
          "targets": []
        }
      }
      """
    ならば レスポンスのステータスコードは 409 である
    かつ エラーメッセージに "listen port" が含まれる

  シナリオ: 特定アプリからターゲットを削除する
    前提 App A は "a1" にルーティングしている
    もし "/api/targets" に次のペイロードで DELETE リクエストを送る:
      """
      { "app_name": "app_a", "target_name": "a2" }
      """
    ならば "targets.json" の "app_a.targets" に "a2" は含まれない

  シナリオ: 有効ターゲットを削除した場合は別ターゲットへフォールバックする
    前提 App A は "a1" にルーティングしている
    もし "/api/targets" に次のペイロードで DELETE リクエストを送る:
      """
      { "app_name": "app_a", "target_name": "a1" }
      """
    ならば "targets.json" の "app_a.active_target" は "a2" である

  シナリオ: アプリを削除する
    もし "/api/apps" に次のペイロードで DELETE リクエストを送る:
      """
      { "app_name": "app_b" }
      """
    ならば "targets.json" の "apps" に "app_b" は含まれない

  シナリオ: 生存チェック API でターゲット状態を取得できる
    もし "/api/health" に GET リクエストを送る
    ならば レスポンスの JSON に "targets.app_a.a1.alive" が含まれる
    かつ レスポンスの JSON に "targets.app_a.a1.latency_ms" が含まれる

  シナリオ: 不正な名前のアプリ/ターゲット作成は拒否される
    もし "/api/apps" に次のペイロードで POST リクエストを送る:
      """
      {
        "app_name": "app.invalid",
        "config": {
          "listen_port": 8083,
          "active_target": "",
          "targets": []
        }
      }
      """
    ならば レスポンスのステータスコードは 400 である

    もし "/api/targets" に次のペイロードで POST リクエストを送る:
      """
      {
        "app_name": "app_a",
        "target": { "name": "target.invalid", "host": "host.docker.internal", "port": 3004 }
      }
      """
    ならば レスポンスのステータスコードは 400 である
