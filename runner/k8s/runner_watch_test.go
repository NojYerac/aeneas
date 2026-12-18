package k8s_test

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/sirupsen/logrus"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/nojyerac/aeneas/domain"
	"github.com/nojyerac/aeneas/runner"
	k8srunner "github.com/nojyerac/aeneas/runner/k8s"
)

const testNamespace = "aeneas"

var _ = Describe("K8sRunner with a closed watch channel", func() {
	var (
		logger     *logrus.Logger
		fakeClient *fake.Clientset
		step       *domain.StepDefinition
	)

	BeforeEach(func() {
		logger = logrus.New()
		logger.SetLevel(logrus.WarnLevel)
		fakeClient = fake.NewSimpleClientset(&corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{Name: testNamespace},
		})
		step = &domain.StepDefinition{
			Name:    "closed-watch",
			Image:   "busybox",
			Command: []string{"true"},
		}
	})

	runExecute := func() chan *runner.Result {
		r := k8srunner.NewK8sRunnerForTest(fakeClient, testNamespace, 0, logger)
		done := make(chan *runner.Result, 1)
		go func() {
			done <- r.Execute(context.Background(), step)
		}()
		return done
	}

	It("returns an error instead of hanging when the watch is already stopped", func() {
		fw := watch.NewFake()
		fw.Stop()
		fakeClient.PrependWatchReactor("jobs", func(_ k8stesting.Action) (bool, watch.Interface, error) {
			return true, fw, nil
		})

		done := runExecute()

		var res *runner.Result
		Eventually(done, 15*time.Second).Should(Receive(&res))
		Expect(res.Error).To(HaveOccurred())
	})

	It("reports success when the job completed while the watch was closed", func() {
		fw := watch.NewFake()
		fw.Stop()
		fakeClient.PrependWatchReactor("jobs", func(_ k8stesting.Action) (bool, watch.Interface, error) {
			return true, fw, nil
		})
		completed := &batchv1.Job{
			Status: batchv1.JobStatus{
				Conditions: []batchv1.JobCondition{
					{Type: batchv1.JobComplete, Status: corev1.ConditionTrue},
				},
			},
		}
		fakeClient.PrependReactor("get", "jobs", func(_ k8stesting.Action) (bool, runtime.Object, error) {
			return true, completed, nil
		})

		done := runExecute()

		var res *runner.Result
		Eventually(done, 15*time.Second).Should(Receive(&res))
		Expect(res.Error).NotTo(HaveOccurred())
	})
})
