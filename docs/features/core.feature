Feature: Multi-App Dynamic Target Switching

  As a developer using devproxy
  I want to switch targets for multiple applications independently
  So that I can manage a complex microservices environment locally

  Background:
    Given the devproxy system is running
    And the following configuration in "targets.json":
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

  Scenario: Switching App A does not affect App B
    Given App A is routing to "a1"
    And App B is routing to "b1"
    When I send a POST request to "/api/switch" with payload:
      """
      { "app_name": "app_a", "target": "a2" }
      """
    Then App A should route to "a2"
    And App B should still route to "b1"
    And the "targets.json" file should update "app_a.active_target" to "a2"
    And the Envoy configuration should update cluster for listener_app_a

  Scenario: Switching App B independently
    Given App A is routing to "a2"
    And App B is routing to "b1"
    When I send a POST request to "/api/switch" with payload:
      """
      { "app_name": "app_b", "target": "b2" }
      """
    Then App B should route to "b2"
    And App A should still route to "a2"

  Scenario: Adding a target to a specific app
    When I send a POST request to "/api/targets" with payload:
      """
      {
        "app_name": "app_a",
        "target": { "name": "a3", "host": "host.docker.internal", "port": 3003 }
      }
      """
    Then "targets.json" should contain target "a3" under "app_a"
    And the Envoy configuration should include cluster "app_a_a3"
