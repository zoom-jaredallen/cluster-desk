import unittest
from unittest.mock import Mock

from delivery_observability import Trial


class DeliveryCleanup(unittest.TestCase):
    def test_only_delete_exact_resource_paths_with_recorded_uids(self):
        trial = Mock(ns="desk-delivery-fixture")
        trial.owned.side_effect = lambda kind, name: {"metadata": {"uid": kind}}
        Trial.teardown(trial)
        calls = [c.args for c in trial.delete.call_args_list]
        self.assertEqual(
            calls[:2],
            [
                (
                    "/apis/kustomize.toolkit.fluxcd.io/v1/namespaces/desk-delivery-fixture/kustomizations/signal",
                    "kustomizations.kustomize.toolkit.fluxcd.io",
                ),
                (
                    "/apis/source.toolkit.fluxcd.io/v1/namespaces/desk-delivery-fixture/gitrepositories/signal",
                    "gitrepositories.source.toolkit.fluxcd.io",
                ),
            ],
        )
        self.assertEqual(
            calls[-1],
            (
                "/api/v1/namespaces/desk-delivery-fixture/serviceaccounts/signal",
                "serviceaccounts",
            ),
        )
        trial.cleanup.assert_called_once()
