package routers

import (
	"go-fcontrol-api/src/configs"
	"go-fcontrol-api/src/controllers"
	"go-fcontrol-api/src/middlewares"
	"go-fcontrol-api/src/repositories"
	"go-fcontrol-api/src/services"

	"github.com/gin-gonic/gin"
)

func InitRouter(router *gin.Engine) error {
	tokens := services.NewTokenService(configs.EnvConfig.Auth.JWTSecret)

	api := router.Group("/api")

	api.GET("", func(c *gin.Context) {
		c.JSON(200, gin.H{
			"message": "Welcome to FControl API 2",
		})
	})

	// Transactions
	categoryRepo := repositories.NewCategoryRepository(configs.DB)
	creditCardRepo := repositories.NewCreditCardRepository(configs.DB)
	transactionRepo := repositories.NewTransactionRepository(configs.DB)
	transactionService := services.NewTransactionService(transactionRepo, categoryRepo, creditCardRepo)
	transactionController := controllers.NewTransactionController(transactionService)
	creditCardImportController := controllers.NewCreditCardImportController(transactionService)
	expense := api.Group("/transaction", middlewares.RequireAuth(tokens))
	{
		expense.GET("", transactionController.GetTransaction)
		expense.GET("/:id", transactionController.GetTransactionByID)
		expense.POST("", transactionController.CreateTransaction)
		expense.PUT("/:id", transactionController.UpdateTransaction)
		expense.PATCH("/:id/installments/:number", transactionController.SetInstallmentPaid)
		expense.POST("/:id/refunds", transactionController.RefundTransaction)
		expense.DELETE("/:id", transactionController.DeleteTransaction)
	}

	// Dashboard
	dashboardController := controllers.NewDashboardController(
		services.NewDashboardService(repositories.NewDashboardRepository(configs.DB)),
	)
	dashboard := api.Group("/dashboard", middlewares.RequireAuth(tokens))
	{
		dashboard.GET("/summary", dashboardController.GetSummary)
	}

	// Users
	userRepo := repositories.NewUserRepository(configs.DB)
	userController := controllers.NewUserController(services.NewUserService(userRepo))
	user := api.Group("/user")
	{
		user.POST("/register", userController.CreateUser)
	}

	// Auth
	authController, err := controllers.NewAuthController(tokens, userRepo, repositories.NewRefreshTokenRepository(configs.DB))
	if err != nil {
		return err
	}
	auth := api.Group("/auth")
	{
		auth.POST("/login", authController.Login)
		auth.POST("/refresh", authController.Refresh)
		auth.POST("/logout", authController.Logout)
		auth.GET("/me", middlewares.RequireAuth(tokens), authController.Me)
	}

	// Categories
	categoryController := controllers.NewCategoryController(services.NewCategoryService(categoryRepo))
	category := api.Group("/category", middlewares.RequireAuth(tokens))
	{
		category.GET("/all", categoryController.GetCategory)
		category.POST("", categoryController.CreateCategory)
		category.PUT("/:id", categoryController.UpdateCategory)
		category.DELETE("/:id", categoryController.DeleteCategory)
	}

	// Cartões de crédito
	creditCardController := controllers.NewCreditCardController(services.NewCreditCardService(creditCardRepo))
	creditCard := api.Group("/credit-card", middlewares.RequireAuth(tokens))
	{
		creditCard.GET("", creditCardController.GetCreditCards)
		creditCard.GET("/summary", creditCardController.GetCreditCardSummary)
		creditCard.GET("/:id", creditCardController.GetCreditCardByID)
		creditCard.GET("/:id/invoice", creditCardController.GetCreditCardInvoice)
		creditCard.PATCH("/:id/invoice", creditCardController.PayCreditCardInvoice)
		creditCard.POST("/:id/import", creditCardImportController.ImportCSV)
		creditCard.POST("", creditCardController.CreateCreditCard)
		creditCard.PUT("/:id", creditCardController.UpdateCreditCard)
		creditCard.DELETE("/:id", creditCardController.DeleteCreditCard)
	}

	return nil
}
