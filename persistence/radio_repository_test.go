package persistence

import (
	"context"

	"github.com/deluan/rest"
	"github.com/navidrome/navidrome/log"
	"github.com/navidrome/navidrome/model"
	"github.com/navidrome/navidrome/model/request"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("RadioRepository", func() {
	var repo model.RadioRepository

	Describe("Admin User", func() {
		BeforeEach(func() {
			ctx := log.NewContext(context.TODO())
			ctx = request.WithUser(ctx, model.User{ID: "userid", UserName: "userid", IsAdmin: true})
			repo = NewRadioRepository(ctx, GetDBXBuilder())
			_ = repo.Put(&radioWithHomePage)
		})

		AfterEach(func() {
			all, _ := repo.GetAll()

			for _, radio := range all {
				_ = repo.Delete(radio.ID)
			}

			for i := range testRadios {
				err := repo.Put(new(testRadios[i]))
				if err != nil {
					panic(err)
				}
			}
		})

		Describe("Count", func() {
			It("returns the number of radios in the DB", func() {
				Expect(repo.CountAll()).To(Equal(int64(2)))
			})
		})

		Describe("Delete", func() {
			It("deletes existing item", func() {
				err := repo.Delete(radioWithHomePage.ID)

				Expect(err).To(BeNil())

				_, err = repo.Get(radioWithHomePage.ID)
				Expect(err).To(MatchError(model.ErrNotFound))
			})
		})

		Describe("Get", func() {
			It("returns an existing item", func() {
				res, err := repo.Get(radioWithHomePage.ID)

				Expect(err).To(BeNil())
				Expect(res.ID).To(Equal(radioWithHomePage.ID))
			})

			It("errors when missing", func() {
				_, err := repo.Get("notanid")

				Expect(err).To(MatchError(model.ErrNotFound))
			})
		})

		Describe("GetAll", func() {
			It("returns all items from the DB", func() {
				all, err := repo.GetAll()
				Expect(err).To(BeNil())
				Expect(all[0].ID).To(Equal(radioWithoutHomePage.ID))
				Expect(all[1].ID).To(Equal(radioWithHomePage.ID))
			})
		})

		Describe("Put", func() {
			It("successfully updates item", func() {
				err := repo.Put(&model.Radio{
					ID:        radioWithHomePage.ID,
					Name:      "New Name",
					StreamUrl: "https://example.com:4533/app",
				})

				Expect(err).To(BeNil())

				item, err := repo.Get(radioWithHomePage.ID)
				Expect(err).To(BeNil())

				Expect(item.HomePageUrl).To(Equal(""))
			})

			It("successfully creates item", func() {
				err := repo.Put(&model.Radio{
					Name:      "New radio",
					StreamUrl: "https://example.com:4533/app",
				})

				Expect(err).To(BeNil())
				Expect(repo.CountAll()).To(Equal(int64(3)))

				all, err := repo.GetAll()
				Expect(err).To(BeNil())
				Expect(all[2].StreamUrl).To(Equal("https://example.com:4533/app"))
			})
		})

		Describe("Update", func() {
			It("only writes the columns sent by the client", func() {
				radio := radioWithHomePage
				radio.UploadedImage = "cover.png"
				Expect(repo.Put(&radio)).To(Succeed())

				Expect(repo.(rest.Persistable).Update(radio.ID, &model.Radio{Name: "Renamed"}, "name")).To(Succeed())

				item, err := repo.Get(radio.ID)
				Expect(err).ToNot(HaveOccurred())
				Expect(item.Name).To(Equal("Renamed"))
				Expect(item.UploadedImage).To(Equal("cover.png"))
				Expect(item.StreamUrl).To(Equal(radio.StreamUrl))
				Expect(item.HomePageUrl).To(Equal(radio.HomePageUrl))
			})

			Context("when the client sends an uploaded image", func() {
				var radio model.Radio
				planted := model.Radio{Name: "Renamed", StreamUrl: "https://example.com/new", UploadedImage: "../../navidrome.db"}

				BeforeEach(func() {
					radio = radioWithHomePage
					radio.UploadedImage = "cover.png"
					Expect(repo.Put(&radio)).To(Succeed())
				})

				It("ignores it when listed with other columns", func() {
					Expect(repo.(rest.Persistable).Update(radio.ID, &planted, "name", "uploadedImage")).To(Succeed())

					item, err := repo.Get(radio.ID)
					Expect(err).ToNot(HaveOccurred())
					Expect(item.Name).To(Equal("Renamed"))
					Expect(item.UploadedImage).To(Equal("cover.png"))
				})

				It("changes nothing when it is the only column", func() {
					Expect(repo.(rest.Persistable).Update(radio.ID, &planted, "uploadedImage")).To(Succeed())

					item, err := repo.Get(radio.ID)
					Expect(err).ToNot(HaveOccurred())
					Expect(item.Name).To(Equal(radio.Name))
					Expect(item.UploadedImage).To(Equal("cover.png"))
				})

				It("ignores it when no columns are listed", func() {
					Expect(repo.(rest.Persistable).Update(radio.ID, &planted)).To(Succeed())

					item, err := repo.Get(radio.ID)
					Expect(err).ToNot(HaveOccurred())
					Expect(item.Name).To(Equal("Renamed"))
					Expect(item.StreamUrl).To(Equal("https://example.com/new"))
					Expect(item.UploadedImage).To(Equal("cover.png"))
				})

				It("does not store it when the update creates a new radio", func() {
					Expect(repo.(rest.Persistable).Update("new-radio-id", &planted, "name", "streamUrl", "uploadedImage")).To(Succeed())

					item, err := repo.Get("new-radio-id")
					Expect(err).ToNot(HaveOccurred())
					Expect(item.Name).To(Equal("Renamed"))
					Expect(item.UploadedImage).To(BeEmpty())
				})
			})
		})

		Describe("Save", func() {
			It("creates a new radio without the client's id or uploaded image", func() {
				id, err := repo.(rest.Persistable).Save(&model.Radio{
					ID:            radioWithHomePage.ID,
					Name:          "Created",
					StreamUrl:     "https://example.com/created",
					UploadedImage: "../../navidrome.db",
				})
				Expect(err).ToNot(HaveOccurred())
				Expect(id).ToNot(Equal(radioWithHomePage.ID))

				item, err := repo.Get(id)
				Expect(err).ToNot(HaveOccurred())
				Expect(item.Name).To(Equal("Created"))
				Expect(item.UploadedImage).To(BeEmpty())

				existing, err := repo.Get(radioWithHomePage.ID)
				Expect(err).ToNot(HaveOccurred())
				Expect(existing.Name).To(Equal(radioWithHomePage.Name))
			})
		})
	})

	Describe("Regular User", func() {
		BeforeEach(func() {
			ctx := log.NewContext(context.TODO())
			ctx = request.WithUser(ctx, model.User{ID: "userid", UserName: "userid", IsAdmin: false})
			repo = NewRadioRepository(ctx, GetDBXBuilder())
		})

		Describe("Count", func() {
			It("returns the number of radios in the DB", func() {
				Expect(repo.CountAll()).To(Equal(int64(2)))
			})
		})

		Describe("Delete", func() {
			It("fails to delete items", func() {
				err := repo.Delete(radioWithHomePage.ID)

				Expect(err).To(Equal(rest.ErrPermissionDenied))
			})
		})

		Describe("Get", func() {
			It("returns an existing item", func() {
				res, err := repo.Get(radioWithHomePage.ID)

				Expect(err).To(BeNil())
				Expect(res.ID).To(Equal(radioWithHomePage.ID))
			})

			It("errors when missing", func() {
				_, err := repo.Get("notanid")

				Expect(err).To(MatchError(model.ErrNotFound))
			})
		})

		Describe("GetAll", func() {
			It("returns all items from the DB", func() {
				all, err := repo.GetAll()
				Expect(err).To(BeNil())
				Expect(all[0].ID).To(Equal(radioWithoutHomePage.ID))
				Expect(all[1].ID).To(Equal(radioWithHomePage.ID))
			})
		})

		Describe("Put", func() {
			It("fails to update item", func() {
				err := repo.Put(&model.Radio{
					ID:        radioWithHomePage.ID,
					Name:      "New Name",
					StreamUrl: "https://example.com:4533/app",
				})

				Expect(err).To(Equal(rest.ErrPermissionDenied))
			})
		})
	})
})
